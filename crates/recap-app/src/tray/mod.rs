//! The system tray icon (architecture §02 › System tray icon): a StatusNotifierItem and its
//! dbusmenu, served on the daemon's own D-Bus connection. Every click becomes a
//! [`Command`](crate::command::Command), the same path global shortcuts and the CLI take.
//!
//! The GUI thread only publishes [`TrayState`] ([`set_recording`]); a task on the Tokio
//! runtime turns that and the settings into D-Bus signals. Without a tray host on the bus
//! (stock GNOME) nothing is shown and nothing else changes.

mod icon;
mod menu;
mod sni;

use std::sync::{Arc, OnceLock};

use futures_util::StreamExt;
use recap_core::settings::Settings;
use tokio::sync::watch;

use crate::{context, daemon};

pub use menu::{Recording, TrayState};

const WATCHER: &str = "org.kde.StatusNotifierWatcher";
const WATCHER_PATH: &str = "/StatusNotifierWatcher";
const MENU_PATH: &str = "/MenuBar";

static STATE: OnceLock<watch::Sender<TrayState>> = OnceLock::new();

fn state() -> &'static watch::Sender<TrayState> {
    STATE.get_or_init(|| watch::channel(TrayState::default()).0)
}

/// The recording in progress, or `None`. Cheap to call often: only changes go out.
pub fn set_recording(recording: Option<Recording>) {
    state().send_if_modified(|s| {
        let changed = s.recording != recording;
        s.recording = recording;
        changed
    });
}

fn debug(message: impl std::fmt::Display) {
    if std::env::var_os("RECAP_DEBUG").is_some() {
        eprintln!("recap: tray: {message}");
    }
}

/// Show the tray icon while `general.tray_icon` is on. Daemon only: needs the bus name.
pub fn follow() {
    let Some(conn) = daemon::connection() else {
        return;
    };
    let conn = conn.clone();
    let ctx = context::get();
    let settings = ctx.settings.subscribe();
    let state = state().subscribe();
    ctx.runtime.spawn(async move {
        if let Err(e) = run(conn, settings, state).await {
            eprintln!("recap: tray icon stopped: {e}");
        }
    });
}

async fn run(
    conn: zbus::Connection,
    mut settings: watch::Receiver<Arc<Settings>>,
    mut state: watch::Receiver<TrayState>,
) -> zbus::Result<()> {
    let dbus = zbus::fdo::DBusProxy::new(&conn).await?;
    // A panel that starts or restarts (waybar reload, plasmashell crash) gets a new watcher.
    let mut watchers = dbus
        .receive_name_owner_changed_with_args(&[(0, WATCHER)])
        .await?;
    let mut tray: Option<Tray> = None;
    loop {
        let s = settings.borrow_and_update().clone();
        let st = state.borrow_and_update().clone();
        match (s.general.tray_icon, tray.as_mut()) {
            (true, None) => match Tray::start(&conn, &s, &st).await {
                Ok(t) => tray = Some(t),
                Err(e) => eprintln!("recap: could not show the tray icon: {e}"),
            },
            (true, Some(t)) => {
                if let Err(e) = t.update(&s, &st).await {
                    debug(format!("update failed: {e}"));
                }
            }
            (false, Some(_)) => {
                if let Some(t) = tray.take() {
                    t.stop().await;
                }
            }
            (false, None) => {}
        }
        tokio::select! {
            r = settings.changed() => if r.is_err() { break },
            r = state.changed() => if r.is_err() { break },
            Some(signal) = watchers.next() => {
                let appeared = signal.args().is_ok_and(|a| a.new_owner().is_some());
                if appeared && let Some(t) = &tray {
                    debug("tray host appeared");
                    t.register().await;
                }
            }
        }
    }
    Ok(())
}

/// The icon while it is shown: the two objects and the bus name.
struct Tray {
    conn: zbus::Connection,
    name: String,
    /// In the Flatpak the item lives on a connection of its own, registered by its unique
    /// name: closing the connection is what makes hosts drop it.
    own_connection: bool,
}

impl Tray {
    async fn start(conn: &zbus::Connection, s: &Settings, st: &TrayState) -> zbus::Result<Self> {
        let own_connection = crate::install::get() == crate::install::Install::Flatpak;
        let conn = if own_connection {
            &zbus::Connection::session().await?
        } else {
            conn
        };
        let server = conn.object_server();
        server
            .at(MENU_PATH, menu::DbusMenu::new(menu::menu(&s.shortcuts, st)))
            .await?;
        server.at(sni::PATH, sni::Item::new(st, MENU_PATH)).await?;
        let name = if own_connection {
            // A sandbox may not own org.kde.* names, and its pid is not unique outside it.
            // The spec allows registering with the connection's unique name instead.
            conn.unique_name()
                .map(|n| n.to_string())
                .ok_or_else(|| zbus::Error::Failure("no unique bus name".into()))?
        } else {
            // The spec's name for an item: one per process and item.
            let name = format!("org.kde.StatusNotifierItem-{}-1", std::process::id());
            conn.request_name(name.as_str()).await?;
            name
        };
        let tray = Self {
            conn: conn.clone(),
            name,
            own_connection,
        };
        tray.register().await;
        Ok(tray)
    }

    /// Tell the tray host about the item. No host is fine: the item waits for one.
    async fn register(&self) {
        let result = self
            .conn
            .call_method(
                Some(WATCHER),
                WATCHER_PATH,
                Some(WATCHER),
                "RegisterStatusNotifierItem",
                &(self.name.as_str(),),
            )
            .await;
        match result {
            Ok(_) => debug(format!("registered as {}", self.name)),
            Err(e) => debug(format!(
                "no tray host ({e}); the icon shows when one starts"
            )),
        }
    }

    async fn update(&self, s: &Settings, st: &TrayState) -> zbus::Result<()> {
        let server = self.conn.object_server();

        let item = server.interface::<_, sni::Item>(sni::PATH).await?;
        let changes = item.get_mut().await.set_state(st);
        if changes.status {
            sni::Item::new_status(item.signal_emitter(), sni::status(st)).await?;
        }
        if changes.tooltip {
            sni::Item::new_tool_tip(item.signal_emitter()).await?;
        }

        let menu = server.interface::<_, menu::DbusMenu>(MENU_PATH).await?;
        let revision = menu
            .get_mut()
            .await
            .set_entries(menu::menu(&s.shortcuts, st));
        if let Some(revision) = revision {
            menu::DbusMenu::layout_updated(menu.signal_emitter(), revision, menu::ROOT).await?;
        }
        Ok(())
    }

    /// Hosts drop the item when its name goes away.
    async fn stop(self) {
        if self.own_connection {
            let _ = self.conn.close().await;
            debug("removed");
            return;
        }
        if let Err(e) = self.conn.release_name(self.name.as_str()).await {
            debug(format!("could not release {}: {e}", self.name));
        }
        let server = self.conn.object_server();
        let _ = server.remove::<sni::Item, _>(sni::PATH).await;
        let _ = server.remove::<menu::DbusMenu, _>(MENU_PATH).await;
        debug("removed");
    }
}
