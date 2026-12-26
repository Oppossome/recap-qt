//! File names and save locations (FEATURES › 07 › File-name patterns, Shared › File names).

use std::path::{MAIN_SEPARATOR, Path, PathBuf, is_separator};

use jiff::civil::DateTime;

pub use crate::folders::*;

/// Default pattern for screenshots: `Screenshot 2026-12-02 14-32-07`.
pub const DEFAULT_SCREENSHOT_PATTERN: &str = "Screenshot {date} {time}";
/// Default pattern for recordings: `Recording 2026-12-02 14-32-07`.
pub const DEFAULT_RECORDING_PATTERN: &str = "Recording {date} {time}";

#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
pub enum PatternError {
    #[error("File name can't be empty")]
    Empty,
    #[error("File name can't contain {0}")]
    Character(char),
    #[error("File name can't be {0}")]
    Reserved(String),
}

/// Characters a file name cannot hold. On Windows `:` would write to a hidden stream.
#[cfg(windows)]
const FORBIDDEN: &[char] = &['/', '\\', ':', '*', '?', '"', '<', '>', '|'];
#[cfg(not(windows))]
const FORBIDDEN: &[char] = &['/'];

/// Device names, which Windows refuses as file names.
#[cfg(windows)]
const RESERVED: &[&str] = &[
    "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8",
    "COM9", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
];
#[cfg(not(windows))]
const RESERVED: &[&str] = &[];

/// Check a pattern; the Settings window shows the same message.
pub fn validate_pattern(pattern: &str) -> Result<(), PatternError> {
    if pattern.trim().is_empty() {
        return Err(PatternError::Empty);
    }
    if let Some(c) = pattern.chars().find(|c| FORBIDDEN.contains(c)) {
        return Err(PatternError::Character(c));
    }
    // Windows reserves these with any extension: `nul.txt` is `NUL` too.
    let name = expand_pattern(pattern, DateTime::MIN, 1);
    let stem = name.split('.').next().unwrap_or_default().trim();
    if RESERVED.iter().any(|r| stem.eq_ignore_ascii_case(r)) {
        return Err(PatternError::Reserved(stem.to_owned()));
    }
    Ok(())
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

/// `<name>-edited` for Editor output (FEATURES › 03 › Export).
pub fn edited_stem(original_stem: &str) -> String {
    format!("{original_stem}-edited")
}

/// `<name> (trimmed)` for Trimmer output (FEATURES › 06 › Export dialog).
pub fn trimmed_stem(original_stem: &str) -> String {
    format!("{original_stem} (trimmed)")
}

/// Pick a path in `dir` for `stem.ext` that does not exist yet, adding ` (2)`, ` (3)`… if needed.
pub fn unique_path(dir: &Path, stem: &str, ext: &str) -> PathBuf {
    unique_path_where(dir, stem, ext, |p| !p.exists())
}

/// [`unique_path`] with the caller's idea of `free`: a path can be spoken for before its file
/// exists.
pub fn unique_path_where(
    dir: &Path,
    stem: &str,
    ext: &str,
    free: impl Fn(&Path) -> bool,
) -> PathBuf {
    let first = dir.join(format!("{stem}.{ext}"));
    if free(&first) {
        return first;
    }
    (2..)
        .map(|i| dir.join(format!("{stem} ({i}).{ext}")))
        .find(|p| free(p))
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
        (Some(rest), Some(home)) if rest.is_empty() || rest.starts_with(is_separator) => {
            let mut path = home;
            path.extend(Path::new(rest.trim_start_matches(is_separator)).components());
            path
        }
        // Component by component, so Windows gets backslashes throughout.
        _ => Path::new(path).components().collect(),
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
            format!("~{MAIN_SEPARATOR}{}", rest.display())
        };
    }
    path.display().to_string()
}

/// `settings.toml` in the [`config_dir`].
pub fn settings_file() -> PathBuf {
    config_dir().join("settings.toml")
}

/// `history` in the [`data_dir`].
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
        assert_eq!(validate_pattern("a/b"), Err(PatternError::Character('/')));
        assert_eq!(validate_pattern("ok {date}"), Ok(()));
    }

    #[cfg(windows)]
    #[test]
    fn validates_patterns_for_windows() {
        assert_eq!(
            validate_pattern("{date} 14:32"),
            Err(PatternError::Character(':'))
        );
        for reserved in ["nul", "CON.old", "com{n}"] {
            assert!(matches!(
                validate_pattern(reserved),
                Err(PatternError::Reserved(_))
            ));
        }
        assert_eq!(validate_pattern("console"), Ok(()));
    }

    #[test]
    fn tilde_round_trips() {
        let home = home_dir().unwrap();
        let dir = home.join("Pictures").join("Recap");
        assert_eq!(expand_tilde("~/Pictures/Recap"), dir);
        assert_eq!(expand_tilde(&contract_tilde(&dir)), dir);
        assert_eq!(expand_tilde("~"), home);
        assert_eq!(expand_tilde("~other/x"), PathBuf::from("~other/x"));
    }

    #[test]
    fn derived_names() {
        assert_eq!(edited_stem("Screenshot x"), "Screenshot x-edited");
        assert_eq!(trimmed_stem("Recording x"), "Recording x (trimmed)");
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
