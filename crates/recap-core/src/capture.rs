//! The [`Capture`] value: what screens hand to each other, and what Quick access and
//! History hold (architecture §04 › The Capture value).

use std::path::PathBuf;
use std::sync::Arc;
use std::time::Duration;

use serde::{Deserialize, Serialize};

use crate::frame::Frame;
use crate::geometry::PxSize;

/// Which audio tracks a recording has.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
pub struct AudioTracks {
    pub system: bool,
    pub mic: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum CaptureKind {
    Screenshot,
    Recording,
    Gif,
}

#[derive(Debug, Clone)]
pub enum Capture {
    Image {
        /// `None` until the image has been saved (copied-only captures).
        path: Option<PathBuf>,
        frame: Arc<Frame>,
    },
    Video {
        path: PathBuf,
        size: PxSize,
        duration: Duration,
        audio: AudioTracks,
    },
    Gif {
        path: PathBuf,
        size: PxSize,
        duration: Duration,
        fps: u32,
    },
}

impl Capture {
    pub fn kind(&self) -> CaptureKind {
        match self {
            Capture::Image { .. } => CaptureKind::Screenshot,
            Capture::Video { .. } => CaptureKind::Recording,
            Capture::Gif { .. } => CaptureKind::Gif,
        }
    }

    pub fn size(&self) -> PxSize {
        match self {
            Capture::Image { frame, .. } => frame.size(),
            Capture::Video { size, .. } | Capture::Gif { size, .. } => *size,
        }
    }

    pub fn path(&self) -> Option<&std::path::Path> {
        match self {
            Capture::Image { path, .. } => path.as_deref(),
            Capture::Video { path, .. } | Capture::Gif { path, .. } => Some(path),
        }
    }

    pub fn duration(&self) -> Option<Duration> {
        match self {
            Capture::Image { .. } => None,
            Capture::Video { duration, .. } | Capture::Gif { duration, .. } => Some(*duration),
        }
    }

    /// The thumbnail badge (see [`badge`]).
    pub fn badge(&self) -> String {
        badge(
            self.kind(),
            self.path(),
            self.duration().unwrap_or_default(),
        )
    }
}

/// The thumbnail badge of Quick access and History cards: `PNG`, `MP4 · m:ss`,
/// `GIF · m:ss` (FEATURES › 05 › Card). `path` tells `MP4` from `WebM`.
pub(crate) fn badge(
    kind: CaptureKind,
    path: Option<&std::path::Path>,
    duration: Duration,
) -> String {
    match kind {
        CaptureKind::Screenshot => "PNG".to_owned(),
        CaptureKind::Recording => format!(
            "{} · {}",
            path.map_or("MP4", video_label),
            format_m_ss(duration)
        ),
        CaptureKind::Gif => format!("GIF · {}", format_m_ss(duration)),
    }
}

/// `MP4` or `WebM`, from the file's extension (Trimmer exports can be WebM).
pub fn video_label(path: &std::path::Path) -> &'static str {
    match path.extension().and_then(|e| e.to_str()) {
        Some(e) if e.eq_ignore_ascii_case("webm") => "WebM",
        _ => "MP4",
    }
}

/// `m:ss`, e.g. `0:07`, `12:30`.
pub fn format_m_ss(d: Duration) -> String {
    let s = d.as_secs();
    format!("{}:{:02}", s / 60, s % 60)
}

/// `MM:SS`, as on the recording timer.
pub fn format_mm_ss(d: Duration) -> String {
    let s = d.as_secs();
    format!("{:02}:{:02}", s / 60, s % 60)
}

/// Human-readable file size: `840 KB`, `2.4 MB`.
pub fn format_bytes(bytes: u64) -> String {
    const KB: f64 = 1024.0;
    let b = bytes as f64;
    if b < KB {
        format!("{bytes} B")
    } else if b < KB * KB {
        format!("{:.0} KB", b / KB)
    } else if b < KB * KB * KB {
        format!("{:.1} MB", b / (KB * KB))
    } else {
        format!("{:.2} GB", b / (KB * KB * KB))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn badges() {
        let v = Capture::Video {
            path: "a.mp4".into(),
            size: PxSize::new(10, 10),
            duration: Duration::from_millis(67_900),
            audio: AudioTracks::default(),
        };
        assert_eq!(v.badge(), "MP4 · 1:07");
        let w = Capture::Video {
            path: "a (trimmed).webm".into(),
            size: PxSize::new(10, 10),
            duration: Duration::from_secs(5),
            audio: AudioTracks::default(),
        };
        assert_eq!(w.badge(), "WebM · 0:05");
        assert_eq!(v.kind(), CaptureKind::Recording);
        let i = Capture::Image {
            path: None,
            frame: Arc::new(Frame::filled(PxSize::new(3, 2), [0; 4])),
        };
        assert_eq!(i.badge(), "PNG");
        assert_eq!(i.size(), PxSize::new(3, 2));
        assert!(i.path().is_none());
    }

    #[test]
    fn time_and_size_formats() {
        assert_eq!(format_mm_ss(Duration::from_secs(65)), "01:05");
        assert_eq!(format_bytes(512), "512 B");
        assert_eq!(format_bytes(840 * 1024), "840 KB");
        assert_eq!(format_bytes(2_516_582), "2.4 MB");
    }
}
