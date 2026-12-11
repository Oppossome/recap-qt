//! Windows (docs/03-windows §04). So far only a placeholder that says the screen cannot be
//! read; the freeze and the window list come with milestone 3, live frames with milestone 5.

use std::sync::Arc;

use crate::{CaptureBackend, CaptureError, Frozen, ScreenLayout};

/// What Qt uses when `QT_QPA_PLATFORM` is unset.
pub const DEFAULT_PLATFORMS: &[&str] = &["windows"];

/// `forced`: what `RECAP_BACKEND` names. There is nothing to choose between here.
pub fn session_backend(
    forced: Option<&str>,
    _runtime: tokio::runtime::Handle,
) -> Arc<dyn CaptureBackend> {
    if let Some(other) = forced.filter(|f| *f != "win32") {
        eprintln!("recap: unknown RECAP_BACKEND '{other}', using win32");
    }
    Arc::new(Win32Backend)
}

pub struct Win32Backend;

impl CaptureBackend for Win32Backend {
    fn name(&self) -> &'static str {
        "win32"
    }

    fn freeze(&self, _screens: &[ScreenLayout]) -> Result<Frozen, CaptureError> {
        Err(CaptureError::Unsupported)
    }

    fn lists_windows(&self) -> bool {
        true
    }
}
