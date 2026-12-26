//! The Trimmer's range rules (FEATURES › 06 › Timeline, Trim panel), in seconds.

use std::path::{Path, PathBuf};

/// Minimum range length.
pub const MIN_LENGTH: f64 = 0.3;

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct TrimRange {
    pub duration: f64,
    pub start: f64,
    pub end: f64,
}

impl TrimRange {
    /// The whole video.
    pub fn new(duration: f64) -> Self {
        let duration = duration.max(MIN_LENGTH);
        Self {
            duration,
            start: 0.0,
            end: duration,
        }
    }

    pub fn length(&self) -> f64 {
        self.end - self.start
    }

    /// Clamped to `[0, end − MIN]`.
    pub fn set_start(&mut self, t: f64) -> f64 {
        self.start = t.clamp(0.0, self.end - MIN_LENGTH);
        self.start
    }

    /// Clamped to `[start + MIN, duration]`.
    pub fn set_end(&mut self, t: f64) -> f64 {
        self.end = t.clamp(self.start + MIN_LENGTH, self.duration);
        self.end
    }

    /// Move the whole range to start at `t`, keeping its length.
    pub fn move_to(&mut self, t: f64) {
        let len = self.length();
        self.start = t.clamp(0.0, self.duration - len);
        self.end = self.start + len;
    }

    /// Where playback (re)starts: outside the range, or at its very end, jump to the start.
    pub fn play_from(&self, t: f64, fps: f64) -> f64 {
        if t < self.start || t >= self.end - 1.0 / fps.max(1.0) {
            self.start
        } else {
            t
        }
    }
}

/// `m:ss.s`, e.g. `0:07.4`, `12:30.0`.
pub fn format_time(t: f64) -> String {
    let t = (t.max(0.0) * 10.0).round() / 10.0;
    let m = (t / 60.0).floor();
    format!("{}:{:04.1}", m as u64, t - m * 60.0)
}

/// `m:ss.s`, `ss.s` or plain seconds; `None` when it is not a time.
pub fn parse_time(s: &str) -> Option<f64> {
    let s = s.trim();
    let (m, rest) = match s.split_once(':') {
        Some((m, r)) => (m.parse::<u64>().ok()? as f64, r),
        None => (0.0, s),
    };
    if rest.is_empty() || !rest.chars().all(|c| c.is_ascii_digit() || c == '.') {
        return None;
    }
    let secs: f64 = rest.parse().ok()?;
    Some(m * 60.0 + secs)
}

/// `(−2.8s)`: the amount cut.
pub fn cut_label(r: &TrimRange) -> String {
    format!("(−{:.1}s)", (r.duration - r.length()).max(0.0))
}

fn stem(source: &Path) -> String {
    source
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_else(|| "Recording".into())
}

/// `<name> (trimmed).<ext>` in `dir`, numbered if taken.
pub fn output_path(dir: &Path, source: &Path, ext: &str) -> PathBuf {
    recap_core::naming::unique_path(dir, &recap_core::naming::trimmed_stem(&stem(source)), ext)
}

/// The recording name with `.gif` (FEATURES › General › File names), numbered if taken.
pub fn gif_path(dir: &Path, source: &Path, taken: &[&Path]) -> PathBuf {
    recap_core::naming::unique_path_where(dir, &stem(source), "gif", |p| {
        !p.exists() && !taken.contains(&p)
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn range_is_clamped() {
        let mut r = TrimRange::new(10.0);
        assert_eq!(r.set_start(-3.0), 0.0);
        assert_eq!(r.set_end(20.0), 10.0);
        r.set_end(4.0);
        assert!(
            (r.set_start(9.0) - (4.0 - MIN_LENGTH)).abs() < 1e-9,
            "start stays MIN before the end"
        );
        assert!(
            (r.set_end(1.0) - (r.start + MIN_LENGTH)).abs() < 1e-9,
            "end stays MIN after the start"
        );
    }

    #[test]
    fn moving_keeps_the_length() {
        let mut r = TrimRange::new(10.0);
        r.set_start(2.0);
        r.set_end(5.0);
        r.move_to(9.0);
        assert_eq!((r.start, r.end), (7.0, 10.0));
        r.move_to(-1.0);
        assert_eq!((r.start, r.end), (0.0, 3.0));
    }

    #[test]
    fn playing_from_outside_jumps_to_the_start() {
        let mut r = TrimRange::new(10.0);
        r.set_start(2.0);
        r.set_end(5.0);
        assert_eq!(r.play_from(1.0, 30.0), 2.0);
        assert_eq!(r.play_from(5.0, 30.0), 2.0);
        assert_eq!(r.play_from(3.0, 30.0), 3.0);
    }

    #[test]
    fn times() {
        assert_eq!(format_time(7.44), "0:07.4");
        assert_eq!(format_time(750.0), "12:30.0");
        assert_eq!(format_time(59.96), "1:00.0");
        assert_eq!(parse_time("1:02.5"), Some(62.5));
        assert_eq!(parse_time(" 4.2 "), Some(4.2));
        assert_eq!(parse_time("12"), Some(12.0));
        for bad in ["", "abc", "1:", "-3", "1:2:3"] {
            assert_eq!(parse_time(bad), None, "{bad}");
        }
    }

    #[test]
    fn labels() {
        let mut r = TrimRange::new(14.2);
        r.set_start(1.2);
        r.set_end(12.6);
        assert_eq!(cut_label(&r), "(−2.8s)");
    }

    #[test]
    fn output_names() {
        let dir = tempfile::tempdir().unwrap();
        let src = Path::new("/x/Recording 2026-12-05 10-00-00.mp4");
        let a = output_path(dir.path(), src, "webm");
        assert_eq!(
            a.file_name().unwrap(),
            "Recording 2026-12-05 10-00-00 (trimmed).webm"
        );
        std::fs::write(&a, b"").unwrap();
        assert_ne!(output_path(dir.path(), src, "webm"), a);
        let gif = gif_path(dir.path(), src, &[]);
        assert_eq!(
            gif.file_name().unwrap(),
            "Recording 2026-12-05 10-00-00.gif"
        );
        // A conversion still running holds its name before the file exists.
        assert_eq!(
            gif_path(dir.path(), src, &[&gif]).file_name().unwrap(),
            "Recording 2026-12-05 10-00-00 (2).gif"
        );
    }
}
