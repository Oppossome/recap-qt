//! Global shortcuts (Settings › Shortcuts), re-applied whenever they change (architecture
//! §04 › Settings store). How they are bound is the platform's business ([`follow`]); this
//! is what it shares with Settings.

// Nothing on Windows binds keys until milestone 4.
#![cfg_attr(windows, allow(dead_code))]

#[cfg_attr(target_os = "linux", path = "linux.rs")]
#[cfg_attr(windows, path = "win32.rs")]
mod platform;

use std::sync::Arc;

use recap_core::settings::{Settings, ShortcutAction, Shortcuts};

pub use platform::follow;

/// `Super+Shift+R` → (`["Super", "Shift"]`, `"R"`).
pub(crate) fn split(combo: &str) -> (Vec<&str>, &str) {
    let mut parts: Vec<&str> = combo.split('+').collect();
    let key = parts.pop().unwrap_or_default();
    (parts, key)
}

fn bound(s: &Shortcuts) -> Vec<(ShortcutAction, String)> {
    ShortcutAction::ALL
        .into_iter()
        .filter_map(|a| Some((a, s.get(a)?.to_owned())))
        .collect()
}

/// While Settings records a shortcut, Recap's own bindings are released so the keys reach
/// the recorder (otherwise "Used by …" could never be seen: those keys are all bound).
static PAUSE: std::sync::OnceLock<tokio::sync::watch::Sender<bool>> = std::sync::OnceLock::new();

fn pause_tx() -> &'static tokio::sync::watch::Sender<bool> {
    PAUSE.get_or_init(|| tokio::sync::watch::channel(false).0)
}

/// Release (`true`) or restore (`false`) the global shortcuts. Any thread.
pub fn set_paused(paused: bool) {
    pause_tx().send_if_modified(|p| std::mem::replace(p, paused) != paused);
}

type Pause = tokio::sync::watch::Receiver<bool>;

/// The keys the desktop actually bound (GlobalShortcuts portal). The desktop has the final
/// say: KDE ignores preferred triggers after the first bind, and the user changes them in
/// its own dialog. `None` when Recap binds its own keys (Sway, Hyprland) or none are bound.
#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct SystemShortcuts {
    /// Each action with its trigger as the desktop describes it (`Meta+Shift+H`; empty: none).
    pub triggers: Vec<(ShortcutAction, String)>,
    /// The desktop can show its shortcut dialog for Recap (portal version 2).
    pub configurable: bool,
}

type SystemTx = tokio::sync::watch::Sender<Option<SystemShortcuts>>;
static SYSTEM: std::sync::OnceLock<SystemTx> = std::sync::OnceLock::new();
static CONFIGURE: tokio::sync::Notify = tokio::sync::Notify::const_new();

fn system_tx() -> &'static SystemTx {
    SYSTEM.get_or_init(|| tokio::sync::watch::channel(None).0)
}

/// Follow what the desktop bound (Settings shows it instead of Recap's preferred keys).
pub fn system() -> tokio::sync::watch::Receiver<Option<SystemShortcuts>> {
    system_tx().subscribe()
}

/// Open the desktop's own dialog for Recap's shortcuts. Any thread.
pub fn configure() {
    CONFIGURE.notify_one();
}

type Rx = tokio::sync::watch::Receiver<Arc<Settings>>;

type TakenTx = tokio::sync::watch::Sender<Vec<ShortcutAction>>;
static TAKEN: std::sync::OnceLock<TakenTx> = std::sync::OnceLock::new();

fn taken_tx() -> &'static TakenTx {
    TAKEN.get_or_init(|| tokio::sync::watch::channel(Vec::new()).0)
}

/// Shortcuts another app already holds, so Recap could not bind them (X11: the key grab
/// was refused). Empty elsewhere.
pub fn taken() -> tokio::sync::watch::Receiver<Vec<ShortcutAction>> {
    taken_tx().subscribe()
}

type ManualTx = tokio::sync::watch::Sender<Option<String>>;
static MANUAL: std::sync::OnceLock<ManualTx> = std::sync::OnceLock::new();

fn manual_tx() -> &'static ManualTx {
    MANUAL.get_or_init(|| tokio::sync::watch::channel(None).0)
}

/// Lines for the user to add to their compositor config, where Recap cannot bind keys
/// itself (the Flatpak on Sway: no socket, no `swaymsg`). `None` otherwise.
pub fn manual() -> tokio::sync::watch::Receiver<Option<String>> {
    manual_tx().subscribe()
}
