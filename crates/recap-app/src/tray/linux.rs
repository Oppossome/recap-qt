//! The tray icon on Linux: what Recap's StatusNotifierItem and menu hold. The `ksni` crate
//! serves them on the bus, on a connection of its own, and registers them with whatever tray
//! host there is. Without one (stock GNOME) nothing is shown and nothing else changes.

use std::sync::Arc;
use std::time::Duration;

use futures_util::StreamExt;
use ksni::TrayMethods;
use ksni::menu::{MenuItem, StandardItem};
use recap_core::settings::{Settings, Shortcuts};
use tokio::sync::watch;

use super::clicks::Clicks;
use super::menu::{self, Entry, TrayState};
use super::{debug, icon, state};
use crate::bridge::daemon::deliver;
use crate::command::Command;
use crate::install::{self, Install};
use crate::{context, daemon};

const WATCHER: &str = "org.kde.StatusNotifierWatcher";

/// Show the tray icon while `general.tray_icon` is on. Daemon only.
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
    // For a start that failed (the watcher refused the item, or went away half way through):
    // ksni follows the watcher only once it has started.
    let mut watchers = zbus::fdo::DBusProxy::new(&conn)
        .await?
        .receive_name_owner_changed_with_args(&[(0, WATCHER)])
        .await?;
    let clicks = Clicks::new(deliver);
    let mut tray: Option<ksni::Handle<Item>> = None;
    // A start failed: the recording state changes every second, so it alone is no reason
    // to try again.
    let mut failed = false;
    loop {
        let s = settings.borrow_and_update().clone();
        let st = state.borrow_and_update().clone();
        if !s.general.tray_icon {
            if let Some(t) = tray.take() {
                t.shutdown().await;
                debug("removed");
            }
        } else if let Some(t) = &tray {
            t.update(|item| {
                item.shortcuts = s.shortcuts.clone();
                item.state = st.clone();
            })
            .await;
            // The library's service stops if it panics, and `update` answers `Some` even
            // when it did so on that very change: only a second round trip is sure to see.
            if t.update(|_| ()).await.is_none() || t.is_stopped() {
                debug("the service stopped; starting it again");
                tray = None;
            }
        }
        if s.general.tray_icon && tray.is_none() && !failed {
            match Item::new(&s.shortcuts, st, clicks.clone()).show().await {
                Ok(t) => tray = Some(t),
                Err(e) => {
                    eprintln!("recap: could not show the tray icon: {e}");
                    failed = true;
                }
            }
        }
        tokio::select! {
            r = settings.changed() => {
                if r.is_err() {
                    break;
                }
                failed = false;
            }
            r = state.changed() => if r.is_err() { break },
            Some(_) = watchers.next() => failed = false,
        }
    }
    Ok(())
}

/// `Super+Shift+R` → `[["Super", "Shift", "R"]]` (dbusmenu `shortcut`: one key chord).
fn dbusmenu_shortcut(combo: &str) -> Vec<Vec<String>> {
    let keys = combo
        .split('+')
        .map(|k| match k {
            "Ctrl" => "Control".to_owned(),
            k => k.to_owned(),
        })
        .collect();
    vec![keys]
}

fn pixmaps(recording: bool) -> Vec<ksni::Icon> {
    icon::pixmaps(recording)
        .into_iter()
        .map(|(width, height, data)| ksni::Icon {
            width,
            height,
            data,
        })
        .collect()
}

/// The item and its menu, as `ksni` asks for them. Its methods are called inside the
/// library's service: they must not block, and must not call [`ksni::Handle::update`].
struct Item {
    shortcuts: Shortcuts,
    state: TrayState,
    icon: Vec<ksni::Icon>,
    attention: Vec<ksni::Icon>,
    clicks: Clicks,
}

impl Item {
    fn new(shortcuts: &Shortcuts, state: TrayState, clicks: Clicks) -> Self {
        Self {
            shortcuts: shortcuts.clone(),
            state,
            icon: pixmaps(false),
            attention: pixmaps(true),
            clicks,
        }
    }

    /// Put the item on the bus. No tray host is fine: it waits for one.
    async fn show(self) -> Result<ksni::Handle<Self>, ksni::Error> {
        // A sandbox may not own org.kde.* names, and its pid is not unique outside it.
        // The spec allows registering with the connection's unique name instead.
        self.disable_dbus_name(install::get() == Install::Flatpak)
            .assume_sni_available(true)
            // Recap has no use for activation tokens: don't hold clicks back for one.
            .xdg_token_timeout(Duration::ZERO)
            .spawn()
            .await
    }
}

impl ksni::Tray for Item {
    /// Left click opens the menu.
    const MENU_ON_ACTIVATE: bool = true;

    fn id(&self) -> String {
        crate::APP_ID.to_owned()
    }

    fn title(&self) -> String {
        "Recap".to_owned()
    }

    /// `NeedsAttention` shows the attention icon (the mark with a red dot).
    fn status(&self) -> ksni::Status {
        if self.state.recording.is_some() {
            ksni::Status::NeedsAttention
        } else {
            ksni::Status::Active
        }
    }

    // No icon name: no `recap` icon is installed into the theme, and some panels show a
    // "missing icon" for an unknown name instead of falling back to the pixmap.
    fn icon_pixmap(&self) -> Vec<ksni::Icon> {
        self.icon.clone()
    }

    fn attention_icon_pixmap(&self) -> Vec<ksni::Icon> {
        self.attention.clone()
    }

    fn tool_tip(&self) -> ksni::ToolTip {
        ksni::ToolTip {
            title: "Recap".to_owned(),
            description: menu::tooltip(&self.state),
            ..Default::default()
        }
    }

    /// Middle click.
    fn secondary_activate(&mut self, _x: i32, _y: i32, _xdg_token: Option<String>) {
        if menu::history_available(&self.state) {
            self.clicks.deliver(Command::History);
        }
    }

    fn menu(&self) -> Vec<MenuItem<Self>> {
        menu::menu(&self.shortcuts, &self.state)
            .into_iter()
            .map(|entry| match entry {
                Entry::Separator(_) => MenuItem::Separator,
                Entry::Item(i) => StandardItem {
                    // `_` marks a mnemonic in dbusmenu labels.
                    label: i.label.replace('_', "__"),
                    enabled: i.enabled,
                    shortcut: i
                        .shortcut
                        .as_deref()
                        .map(dbusmenu_shortcut)
                        .unwrap_or_default(),
                    // A host may report a click on a greyed item all the same.
                    activate: Box::new(move |item: &mut Self, _| {
                        if i.enabled {
                            item.clicks.click(i.command.clone());
                        }
                    }),
                    ..Default::default()
                }
                .into(),
            })
            .collect()
    }

    fn menu_close(&mut self) {
        self.clicks.closed();
    }

    fn tray_available(&self) {
        debug("tray host appeared");
    }

    /// `true`: keep the item and wait for a host.
    fn tray_unavailable(&self, reason: ksni::Error) -> bool {
        debug(format!(
            "no tray host ({reason}); the icon shows when one starts"
        ));
        true
    }
}

/// Nothing to do: the icon goes with its bus connection when the process exits.
pub fn hide() {}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::tray::menu::Recording;
    use ksni::Tray;

    fn item(state: TrayState) -> Item {
        let mut shortcuts = Shortcuts::default();
        shortcuts.set(
            recap_core::settings::ShortcutAction::Screenshot,
            Some("Ctrl+Shift+S".into()),
        );
        Item::new(&shortcuts, state, Clicks::new(|_| {}))
    }

    fn recording(seconds: u64, paused: bool) -> TrayState {
        TrayState {
            recording: Some(Recording { seconds, paused }),
        }
    }

    /// Label, enabled and shortcut.
    type Served = (String, bool, Vec<Vec<String>>);

    /// What the library is handed, separators as `None`.
    fn entries(item: &Item) -> Vec<Option<Served>> {
        item.menu()
            .into_iter()
            .map(|m| match m {
                MenuItem::Standard(i) => {
                    assert!(i.visible);
                    Some((i.label, i.enabled, i.shortcut))
                }
                MenuItem::Separator => None,
                other => panic!("unexpected {other:?}"),
            })
            .collect()
    }

    #[test]
    fn shortcuts_name_keys_as_dbusmenu_does() {
        assert_eq!(
            dbusmenu_shortcut("Ctrl+Shift+S"),
            [vec!["Control".to_owned(), "Shift".into(), "S".into()]]
        );
    }

    #[test]
    fn recording_needs_attention_and_shows_the_time() {
        assert_eq!(item(TrayState::default()).status(), ksni::Status::Active);
        assert_eq!(
            item(recording(5, false)).status(),
            ksni::Status::NeedsAttention
        );
        assert_eq!(item(TrayState::default()).tool_tip().description, "");
        assert_eq!(item(TrayState::default()).tool_tip().title, "Recap");
        assert_eq!(
            item(recording(75, false)).tool_tip().description,
            "Recording · 01:15"
        );
        assert_eq!(
            item(recording(75, true)).tool_tip().description,
            "Recording paused · 01:15"
        );
    }

    #[test]
    fn the_served_menu_has_the_models_labels_shortcuts_and_states() {
        for state in [TrayState::default(), recording(1, false)] {
            let item = item(state.clone());
            let model: Vec<_> = menu::menu(&item.shortcuts, &state)
                .into_iter()
                .map(|e| match e {
                    Entry::Separator(_) => None,
                    Entry::Item(i) => Some((
                        i.label.to_owned(),
                        i.enabled,
                        i.shortcut
                            .as_deref()
                            .map(dbusmenu_shortcut)
                            .unwrap_or_default(),
                    )),
                })
                .collect();
            assert_eq!(entries(&item), model);
        }
    }

    /// The library keeps an item's id only while the menu keeps its shape or the item its
    /// label: a click that races the start of a recording must not land on another action.
    #[test]
    fn recording_changes_the_menus_length() {
        assert_ne!(
            entries(&item(TrayState::default())).len(),
            entries(&item(recording(0, false))).len()
        );
    }
}
