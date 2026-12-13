//! Picking the backend for a Linux session.

use std::sync::Arc;

use crate::session::{self, Desktop, QtPlatform, qt_platform};
use crate::{CaptureBackend, kwin, portal, x11};

/// What Qt tries, in order, when `QT_QPA_PLATFORM` is unset.
pub const DEFAULT_PLATFORMS: &[&str] = &["wayland", "xcb"];

/// `forced`: what `RECAP_BACKEND` names.
pub fn session_backend(
    forced: Option<&str>,
    runtime: tokio::runtime::Handle,
) -> Arc<dyn CaptureBackend> {
    match forced {
        Some("portal") => Arc::new(portal::PortalBackend::new(runtime)),
        Some("kwin") => Arc::new(kwin::KwinBackend::new(runtime)),
        Some("x11") => x11_or_portal(runtime),
        Some(other) => {
            eprintln!("recap: unknown RECAP_BACKEND '{other}', using the portal");
            Arc::new(portal::PortalBackend::new(runtime))
        }
        None if qt_platform() == QtPlatform::X11 => x11_or_portal(runtime),
        None if session::desktop() == Some(Desktop::Kde) => {
            Arc::new(kwin::KwinBackend::new(runtime))
        }
        None => Arc::new(portal::PortalBackend::new(runtime)),
    }
}

fn x11_or_portal(runtime: tokio::runtime::Handle) -> Arc<dyn CaptureBackend> {
    match x11::X11Backend::connect() {
        Some(b) => Arc::new(b),
        None => Arc::new(portal::PortalBackend::new(runtime)),
    }
}
