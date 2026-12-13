//! Global shortcuts (Settings › Shortcuts), re-applied whenever they change (architecture
//! §04 › Settings store). How they are bound is the platform's business ([`follow`]); this
//! is what it shares with Settings.

#[cfg_attr(target_os = "linux", path = "linux.rs")]
#[cfg_attr(windows, path = "win32.rs")]
mod platform;
#[cfg(windows)]
mod win_keys;
#[cfg(target_os = "linux")]
mod x11_keys;

use std::sync::{Arc, LazyLock};

use tokio::sync::watch;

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
static PAUSE: LazyLock<watch::Sender<bool>> = LazyLock::new(|| watch::Sender::new(false));

/// Release (`true`) or restore (`false`) the global shortcuts. Any thread.
pub fn set_paused(paused: bool) {
    PAUSE.send_if_modified(|p| std::mem::replace(p, paused) != paused);
}

type Pause = watch::Receiver<bool>;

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

static SYSTEM: LazyLock<watch::Sender<Option<SystemShortcuts>>> =
    LazyLock::new(|| watch::Sender::new(None));
static CONFIGURE: tokio::sync::Notify = tokio::sync::Notify::const_new();

/// Follow what the desktop bound (Settings shows it instead of Recap's preferred keys).
pub fn system() -> watch::Receiver<Option<SystemShortcuts>> {
    SYSTEM.subscribe()
}

/// Open the desktop's own dialog for Recap's shortcuts. Any thread.
pub fn configure() {
    CONFIGURE.notify_one();
}

type Rx = watch::Receiver<Arc<Settings>>;

static TAKEN: LazyLock<watch::Sender<Vec<ShortcutAction>>> =
    LazyLock::new(|| watch::Sender::new(Vec::new()));

/// Shortcuts another app already holds, so Recap could not bind them (X11: the key grab
/// was refused). Empty elsewhere.
pub fn taken() -> watch::Receiver<Vec<ShortcutAction>> {
    TAKEN.subscribe()
}

static MANUAL: LazyLock<watch::Sender<Option<String>>> = LazyLock::new(|| watch::Sender::new(None));

/// Lines for the user to add to their compositor config, where Recap cannot bind keys
/// itself (the Flatpak on Sway: no socket, no `swaymsg`). `None` otherwise.
pub fn manual() -> watch::Receiver<Option<String>> {
    MANUAL.subscribe()
}
