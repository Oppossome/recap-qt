//! The system tray icon (architecture §02 › System tray icon): on Linux a StatusNotifierItem
//! and its dbusmenu, served on the daemon's own D-Bus connection. Every click becomes a
//! [`Command`](crate::command::Command), the same path global shortcuts and the CLI take.
//!
//! The GUI thread only publishes [`TrayState`] ([`set_recording`]); the platform's part
//! ([`follow`]) turns that and the settings into what the desktop shows.

#[cfg(target_os = "linux")]
mod dbusmenu;
// Nothing on Windows shows these until milestone 4.
#[cfg_attr(windows, allow(dead_code))]
mod icon;
#[cfg_attr(windows, allow(dead_code))]
mod menu;
#[cfg_attr(target_os = "linux", path = "linux.rs")]
#[cfg_attr(windows, path = "win32.rs")]
mod platform;
#[cfg(target_os = "linux")]
mod sni;

use std::sync::OnceLock;

use tokio::sync::watch;

pub use menu::{Recording, TrayState};
pub use platform::follow;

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
