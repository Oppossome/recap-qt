//! Shared vocabulary for Recap. No Qt, no I/O beyond the filesystem.
//!
//! See `docs/02-architecture/index.html` §04 › recap-core.

pub mod capture;
pub mod colour;
#[cfg_attr(windows, path = "folders_win32.rs")]
#[cfg_attr(target_os = "linux", path = "folders_xdg.rs")]
mod folders;
pub mod frame;
pub mod fsutil;
pub mod geometry;
pub mod history;
pub mod naming;
pub mod quick_access;
pub mod selection;
pub mod settings;
pub mod sync;

pub use capture::{AudioTracks, Capture, CaptureKind};
pub use frame::{Frame, FrozenDesktop, FrozenScreen, Output, PixelFormat, PngError, VideoFrame};
pub use geometry::{PxPoint, PxRect, PxSize, Scale};
pub use settings::{Settings, SettingsSection, SettingsStore};
