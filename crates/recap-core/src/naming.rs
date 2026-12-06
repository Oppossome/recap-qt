//! File names and save locations (FEATURES › 07 › File-name patterns, Shared › File names).

use std::path::{Path, PathBuf};

use jiff::civil::DateTime;

/// Default pattern for screenshots: `Screenshot 2026-12-02 14-32-07`.
pub const DEFAULT_SCREENSHOT_PATTERN: &str = "Screenshot {date} {time}";
/// Default pattern for recordings: `Recording 2026-12-02 14-32-07`.
pub const DEFAULT_RECORDING_PATTERN: &str = "Recording {date} {time}";

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum PatternError {
    #[error("File name can't be empty")]
    Empty,
    #[error("File name can't contain /")]
    Slash,
}

/// Check a pattern; the Settings window shows the same message.
pub fn validate_pattern(pattern: &str) -> Result<(), PatternError> {
    if pattern.trim().is_empty() {
        Err(PatternError::Empty)
    } else if pattern.contains('/') {
        Err(PatternError::Slash)
    } else {
        Ok(())
    }
}

/// Expand `{date}`, `{time}` and `{n}` in a pattern. The extension is not added here.
pub fn expand_pattern(pattern: &str, at: DateTime, n: u32) -> String {
    let date = format!("{:04}-{:02}-{:02}", at.year(), at.month(), at.day());
    let time = format!("{:02}-{:02}-{:02}", at.hour(), at.minute(), at.second());
    pattern
        .replace("{date}", &date)
        .replace("{time}", &time)
        .replace("{n}", &n.to_string())
}

/// Local wall-clock time now (falls back to UTC if the zone is unknown).
pub fn now_local() -> DateTime {
    jiff::ZonedDateTime::now().datetime()
}

/// `<name>-edited.<ext>` for Editor output (FEATURES › 03 › Export).
pub fn edited_name(original_stem: &str, ext: &str) -> String {
    format!("{original_stem}-edited.{ext}")
}

/// `<name> (trimmed).<ext>` for Trimmer output (FEATURES › 06 › Export dialog).
pub fn trimmed_name(original_stem: &str, ext: &str) -> String {
    format!("{original_stem} (trimmed).{ext}")
}

/// Pick a path in `dir` for `stem.ext` that does not exist yet, adding ` (2)`, ` (3)`… if needed.
pub fn unique_path(dir: &Path, stem: &str, ext: &str) -> PathBuf {
    let first = dir.join(format!("{stem}.{ext}"));
    if !first.exists() {
        return first;
    }
    (2..)
        .map(|i| dir.join(format!("{stem} ({i}).{ext}")))
        .find(|p| !p.exists())
        .expect("unbounded range")
}

/// A free path in `dir` for a new file named by `pattern`.
///
/// `{n}` counts up from 1 until the name is free; patterns without `{n}` get ` (2)`, ` (3)`…
/// on a clash instead.
pub fn next_path(dir: &Path, pattern: &str, at: DateTime, ext: &str) -> PathBuf {
    if pattern.contains("{n}") {
        (1..)
            .map(|n| dir.join(format!("{}.{ext}", expand_pattern(pattern, at, n))))
            .find(|p| !p.exists())
            .expect("unbounded range")
    } else {
        unique_path(dir, &expand_pattern(pattern, at, 1), ext)
    }
}

/// Expand a leading `~` to the home directory.
pub fn expand_tilde(path: &str) -> PathBuf {
    match (path.strip_prefix('~'), home_dir()) {
        (Some(rest), Some(home)) if rest.is_empty() || rest.starts_with('/') => {
            home.join(rest.trim_start_matches('/'))
        }
        _ => PathBuf::from(path),
    }
}

/// Replace the home directory with `~` for display.
pub fn contract_tilde(path: &Path) -> String {
    if let Some(home) = home_dir()
        && let Ok(rest) = path.strip_prefix(&home)
    {
        return if rest.as_os_str().is_empty() {
            "~".to_owned()
        } else {
            format!("~/{}", rest.display())
        };
    }
    path.display().to_string()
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

/// `$XDG_CONFIG_HOME/recap/settings.toml`.
pub fn settings_file() -> PathBuf {
    config_dir().join("settings.toml")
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

/// `$XDG_DATA_HOME/recap/history/`.
pub fn history_dir() -> PathBuf {
    data_dir().join("history")
}

#[cfg(test)]
mod tests {
    use super::*;
    use jiff::civil::date;

    #[test]
    fn expands_placeholders() {
        let at = date(2026, 12, 2).at(14, 32, 7, 0);
        assert_eq!(
            expand_pattern(DEFAULT_SCREENSHOT_PATTERN, at, 1),
            "Screenshot 2026-12-02 14-32-07"
        );
        assert_eq!(expand_pattern("shot-{n}", at, 12), "shot-12");
    }

    #[test]
    fn validates_patterns() {
        assert_eq!(validate_pattern("  "), Err(PatternError::Empty));
        assert_eq!(validate_pattern("a/b"), Err(PatternError::Slash));
        assert_eq!(validate_pattern("ok {date}"), Ok(()));
    }

    #[test]
    fn derived_names() {
        assert_eq!(
            edited_name("Screenshot x", "png"),
            "Screenshot x-edited.png"
        );
        assert_eq!(
            trimmed_name("Recording x", "mp4"),
            "Recording x (trimmed).mp4"
        );
    }

    #[test]
    fn unique_path_counts_up() {
        let dir = tempfile::tempdir().unwrap();
        let p1 = unique_path(dir.path(), "a", "png");
        assert_eq!(p1.file_name().unwrap(), "a.png");
        std::fs::write(&p1, b"").unwrap();
        let p2 = unique_path(dir.path(), "a", "png");
        assert_eq!(p2.file_name().unwrap(), "a (2).png");
    }

    #[test]
    fn next_path_counts_n() {
        let dir = tempfile::tempdir().unwrap();
        let at = date(2026, 12, 2).at(14, 32, 7, 0);
        let p1 = next_path(dir.path(), "shot-{n}", at, "png");
        assert_eq!(p1.file_name().unwrap(), "shot-1.png");
        std::fs::write(&p1, b"").unwrap();
        let p2 = next_path(dir.path(), "shot-{n}", at, "png");
        assert_eq!(p2.file_name().unwrap(), "shot-2.png");
        let p3 = next_path(dir.path(), DEFAULT_SCREENSHOT_PATTERN, at, "png");
        assert_eq!(
            p3.file_name().unwrap(),
            "Screenshot 2026-12-02 14-32-07.png"
        );
    }
}
