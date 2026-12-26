//! Where Recap keeps its files on Linux: the XDG base directories.

use std::path::{Path, PathBuf};

/// Where screenshots go unless Settings says otherwise.
pub fn default_screenshots_dir() -> String {
    "~/Pictures/Recap".to_owned()
}

/// Where recordings go unless Settings says otherwise.
pub fn default_recordings_dir() -> String {
    "~/Videos/Recap".to_owned()
}

pub fn home_dir() -> Option<PathBuf> {
    std::env::var_os("HOME")
        .filter(|h| !h.is_empty())
        .map(PathBuf::from)
}

fn xdg_dir(var: &str, fallback: &str) -> PathBuf {
    std::env::var_os(var)
        .filter(|v| !v.is_empty())
        .map(PathBuf::from)
        .filter(|p| p.is_absolute())
        .unwrap_or_else(|| {
            home_dir()
                .unwrap_or_else(|| PathBuf::from("/tmp"))
                .join(fallback)
        })
}

/// `$XDG_CONFIG_HOME/recap`.
pub fn config_dir() -> PathBuf {
    xdg_dir("XDG_CONFIG_HOME", ".config").join("recap")
}

/// `$XDG_DATA_HOME/recap`.
pub fn data_dir() -> PathBuf {
    xdg_dir("XDG_DATA_HOME", ".local/share").join("recap")
}

/// `$XDG_STATE_HOME/recap`: the log.
pub fn state_dir() -> PathBuf {
    xdg_dir("XDG_STATE_HOME", ".local/state").join("recap")
}

/// `$XDG_CONFIG_HOME/autostart/recap.desktop`: the "Launch at login" entry.
pub fn autostart_file() -> PathBuf {
    xdg_dir("XDG_CONFIG_HOME", ".config")
        .join("autostart")
        .join("recap.desktop")
}

/// `$XDG_DATA_HOME/applications`: launcher entries.
pub fn applications_dir() -> PathBuf {
    xdg_dir("XDG_DATA_HOME", ".local/share").join("applications")
}

/// `recap/managed.toml` in each of `$XDG_CONFIG_DIRS` (default `/etc/xdg`), then in
/// `$XDG_CONFIG_HOME`: lowest precedence first (settings › [`Managed`](crate::settings::Managed)).
/// NixOS writes `/etc/xdg/recap/managed.toml`, Home Manager `~/.config/recap/managed.toml`.
pub fn managed_settings_files() -> Vec<PathBuf> {
    let dirs = std::env::var("XDG_CONFIG_DIRS")
        .ok()
        .filter(|d| !d.trim().is_empty())
        .unwrap_or_else(|| "/etc/xdg".to_owned());
    // XDG_CONFIG_DIRS lists the most important directory first.
    let mut files: Vec<PathBuf> = dirs
        .split(':')
        .filter(|d| Path::new(d).is_absolute())
        .rev()
        .map(|d| Path::new(d).join("recap").join("managed.toml"))
        .collect();
    files.push(config_dir().join("managed.toml"));
    files.dedup();
    files
}

/// `$XDG_RUNTIME_DIR/recap`: files that only live as long as the session (Quick access
/// drag-out copies of unsaved captures). Falls back to `$XDG_CACHE_HOME/recap/run`.
pub fn runtime_dir() -> PathBuf {
    match std::env::var_os("XDG_RUNTIME_DIR") {
        Some(d) if !d.is_empty() => PathBuf::from(d).join("recap"),
        _ => xdg_dir("XDG_CACHE_HOME", ".cache")
            .join("recap")
            .join("run"),
    }
}
