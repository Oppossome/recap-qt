//! Everything that reads the screen, behind one trait (architecture §04 › recap-capture).
//!
//! Backends are picked once at start-up by [`probe`]:
//!
//! | Backend | Freeze | Windows |
//! |---------|--------|---------|
//! | [`kwin::KwinBackend`] (KDE) | KWin ScreenShot2, else the portal | none |
//! | [`portal::PortalBackend`] (GNOME, Hyprland, fallback) | Portal Screenshot | none |
//! | [`test_pattern::TestBackend`] (offscreen, CI, `RECAP_BACKEND=test`) | synthetic desktop | its fake windows |
//!
//! Recording reads live frames through [`CaptureBackend::screencast`]: the ScreenCast portal
//! and PipeWire, or a moving test pattern. The wlroots backend (wlr-screencopy, compositor
//! IPC for windows) comes later. Window lists for snapping come from [`windows`], per desktop.

pub mod kwin;
pub mod portal;
mod portal_cast;
pub mod screencast;
pub mod test_pattern;
pub mod windows;

use std::sync::Arc;

use recap_core::{Frame, FrozenDesktop, FrozenScreen, Output, PxRect, PxSize, Scale};

/// A monitor as the toolkit sees it. Qt knows where it can place the overlay windows, so
/// the app passes its screen list in; the backend fills it with pixels.
#[derive(Debug, Clone, PartialEq)]
pub struct ScreenLayout {
    /// Connector name, e.g. `DP-1`.
    pub name: String,
    /// Position and size in the global desktop, in **logical** pixels.
    pub logical: PxRect,
    /// Device pixels per logical pixel.
    pub scale: Scale,
}

/// A top-level window that a click can snap to.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WindowInfo {
    pub title: String,
    /// In global device pixels, the same space as [`Output::geometry`].
    pub rect: PxRect,
}

/// What [`CaptureBackend::freeze`] saw.
#[derive(Debug, Clone)]
pub struct Frozen {
    pub desktop: FrozenDesktop,
    /// The windows on it at that moment, topmost first, in global device pixels. Empty
    /// unless the backend [lists windows](CaptureBackend::lists_windows) itself.
    pub windows: Vec<WindowInfo>,
}

#[derive(Debug, thiserror::Error)]
pub enum CaptureError {
    #[error("no screens to capture")]
    NoScreens,
    #[error("screen capture was not allowed")]
    Denied,
    #[error("this desktop cannot record the screen")]
    Unsupported,
    #[error("screenshot portal: {0}")]
    Portal(String),
    #[error("window list: {0}")]
    Windows(String),
    #[error("could not read the screenshot: {0}")]
    Io(#[from] std::io::Error),
    #[error(transparent)]
    Png(#[from] recap_core::PngError),
}

pub trait CaptureBackend: Send + Sync {
    /// Short name for logs: `portal`, `test`.
    fn name(&self) -> &'static str;

    /// One still image per screen, all from the same instant (01, 02, OCR, colour pick).
    ///
    /// Blocking: call it off the GUI thread. The order of the result matches `screens`.
    fn freeze(&self, screens: &[ScreenLayout]) -> Result<Frozen, CaptureError>;

    /// Whether [`freeze`](Self::freeze) reports the windows itself (the test desktop), so
    /// the desktop's [`windows::WindowSource`] is not needed.
    fn lists_windows(&self) -> bool {
        false
    }

    /// Start reading the live screens for recording (04). May ask the user first (portal
    /// dialog). Blocking: call it off the GUI thread. Dropping the result ends the cast.
    fn screencast(
        &self,
        _screens: &[ScreenLayout],
    ) -> Result<Box<dyn screencast::Screencast>, CaptureError> {
        Err(CaptureError::Unsupported)
    }
}

/// Pick the backend for this session.
///
/// `RECAP_BACKEND=portal|kwin|test` forces one. Otherwise the offscreen Qt platform (CI,
/// the `--grab` check) gets the test pattern, KDE gets KWin and everything else the portal.
pub fn probe(runtime: tokio::runtime::Handle) -> Arc<dyn CaptureBackend> {
    let forced = std::env::var("RECAP_BACKEND").ok();
    let offscreen = std::env::var("QT_QPA_PLATFORM").is_ok_and(|p| p == "offscreen");
    match forced.as_deref() {
        Some("test") => Arc::new(test_pattern::TestBackend::from_env()),
        Some("portal") => Arc::new(portal::PortalBackend::new(runtime)),
        Some("kwin") => Arc::new(kwin::KwinBackend::new(runtime)),
        Some(other) => {
            eprintln!("recap: unknown RECAP_BACKEND '{other}', using the portal");
            Arc::new(portal::PortalBackend::new(runtime))
        }
        None if offscreen => Arc::new(test_pattern::TestBackend::from_env()),
        None if windows::detect() == Some(windows::Desktop::Kde) => {
            Arc::new(kwin::KwinBackend::new(runtime))
        }
        None => Arc::new(portal::PortalBackend::new(runtime)),
    }
}

/// Cut one image of the whole desktop into one frame per screen.
///
/// Portals return a single image covering every monitor. Its pixel size need not match
/// any one scale (mixed-DPI setups), so screens are placed by their share of the logical
/// bounding box.
pub fn split_desktop(
    image: &Frame,
    screens: &[ScreenLayout],
) -> Result<FrozenDesktop, CaptureError> {
    let first = screens.first().ok_or(CaptureError::NoScreens)?;
    let (mut x0, mut y0) = (first.logical.x, first.logical.y);
    let (mut x1, mut y1) = (first.logical.right(), first.logical.bottom());
    for s in screens {
        x0 = x0.min(s.logical.x);
        y0 = y0.min(s.logical.y);
        x1 = x1.max(s.logical.right());
        y1 = y1.max(s.logical.bottom());
    }
    let kx = image.width() as f64 / (x1 - x0).max(1) as f64;
    let ky = image.height() as f64 / (y1 - y0).max(1) as f64;

    let screens = screens
        .iter()
        .map(|s| {
            let l = (((s.logical.x - x0) as f64) * kx).round() as i32;
            let t = (((s.logical.y - y0) as f64) * ky).round() as i32;
            let r = (((s.logical.right() - x0) as f64) * kx).round() as i32;
            let b = (((s.logical.bottom() - y0) as f64) * ky).round() as i32;
            let rect = PxRect::new(l, t, (r - l).max(0) as u32, (b - t).max(0) as u32);
            // A screen outside the image (should not happen) gets a black frame rather
            // than failing the whole capture.
            let frame = image.crop(rect).unwrap_or_else(|| {
                Frame::filled(
                    PxSize::new(rect.width.max(1), rect.height.max(1)),
                    [0, 0, 0, 255],
                )
            });
            FrozenScreen {
                output: Output {
                    name: s.name.clone(),
                    geometry: PxRect::from_origin_size(rect.origin(), frame.size()),
                    scale: Scale(frame.width() as f64 / s.logical.width.max(1) as f64),
                },
                frame,
            }
        })
        .collect();
    Ok(FrozenDesktop { screens })
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::PxPoint;

    fn layout(name: &str, x: i32, y: i32, w: u32, h: u32, scale: f64) -> ScreenLayout {
        ScreenLayout {
            name: name.into(),
            logical: PxRect::new(x, y, w, h),
            scale: Scale(scale),
        }
    }

    /// Each pixel encodes its own position, so crops can be checked exactly.
    fn coords(w: u32, h: u32) -> Frame {
        let mut d = Vec::with_capacity((w * h * 4) as usize);
        for y in 0..h {
            for x in 0..w {
                d.extend_from_slice(&[(x % 256) as u8, (y % 256) as u8, (x / 256) as u8, 255]);
            }
        }
        Frame::new(PxSize::new(w, h), d).unwrap()
    }

    #[test]
    fn single_screen_is_the_whole_image() {
        let img = coords(200, 100);
        let d = split_desktop(&img, &[layout("DP-1", 0, 0, 100, 50, 2.0)]).unwrap();
        assert_eq!(d.screens.len(), 1);
        assert_eq!(d.screens[0].frame, img);
        assert_eq!(d.screens[0].output.scale, Scale(2.0));
    }

    #[test]
    fn side_by_side_screens() {
        let img = coords(300, 100);
        let d = split_desktop(
            &img,
            &[
                layout("A", 0, 0, 100, 100, 1.0),
                layout("B", 100, 0, 200, 100, 1.0),
            ],
        )
        .unwrap();
        assert_eq!(d.screens[0].frame.size(), PxSize::new(100, 100));
        assert_eq!(d.screens[1].frame.size(), PxSize::new(200, 100));
        assert_eq!(d.screens[1].output.geometry, PxRect::new(100, 0, 200, 100));
        assert_eq!(
            d.screens[1].frame.pixel(PxPoint::new(0, 0)),
            Some([100, 0, 0, 255])
        );
    }

    #[test]
    fn negative_origins_and_gaps() {
        // B sits left of A and lower; the bounding box has an empty corner.
        let img = coords(200, 150);
        let d = split_desktop(
            &img,
            &[
                layout("A", 0, 0, 100, 100, 1.0),
                layout("B", -100, 50, 100, 100, 1.0),
            ],
        )
        .unwrap();
        assert_eq!(d.screens[0].output.geometry, PxRect::new(100, 0, 100, 100));
        assert_eq!(d.screens[1].output.geometry, PxRect::new(0, 50, 100, 100));
    }

    #[test]
    fn no_screens_is_an_error() {
        assert!(matches!(
            split_desktop(&coords(1, 1), &[]),
            Err(CaptureError::NoScreens)
        ));
    }
}
