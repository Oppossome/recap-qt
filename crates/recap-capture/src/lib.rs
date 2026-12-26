//! Everything that reads the screen, behind one trait (architecture §04 › recap-capture).
//!
//! Backends are picked once at start-up by [`probe`]:
//!
//! | Backend | Freeze | Windows |
//! |---------|--------|---------|
//! | `kwin::KwinBackend` (KDE) | KWin ScreenShot2, else the portal | none |
//! | `portal::PortalBackend` (GNOME, Hyprland, fallback) | Portal Screenshot | none |
//! | `x11::X11Backend` (X11 sessions) | MIT-SHM `GetImage` of the root window | EWMH |
//! | `win32::Win32Backend` (Windows) | GDI `BitBlt` of the virtual desktop | `EnumWindows` + DWM |
//! | [`test_pattern::TestBackend`] (offscreen, CI, `RECAP_BACKEND=test`) | synthetic desktop | its fake windows |
//!
//! Recording and scrolling capture read live frames through [`CaptureBackend::screencast`]:
//! the ScreenCast portal and PipeWire, X11 grabs, Desktop Duplication, or the test desktop.
//! Scrolling capture also turns the wheel ([`screencast::AutoScroll`]): the RemoteDesktop
//! portal, XTest, `SendInput`, or the test desktop's page. The wlroots backend (wlr-screencopy, compositor
//! IPC for windows) comes later. Window lists for snapping come from [`window_list`], per desktop.

#[cfg(target_os = "linux")]
pub mod kwin;
#[cfg(target_os = "linux")]
mod linux;
#[cfg(target_os = "linux")]
pub mod portal;
#[cfg(target_os = "linux")]
mod portal_cast;
pub mod screencast;
pub mod session;
pub mod test_pattern;
#[cfg(windows)]
pub mod win32;
pub mod window_list;
#[cfg(target_os = "linux")]
pub mod x11;

use std::sync::Arc;

pub use session::{QtPlatform, qt_platform};

#[cfg(target_os = "linux")]
use linux::{DEFAULT_PLATFORMS, session_backend};
#[cfg(windows)]
use win32::{DEFAULT_PLATFORMS, session_backend};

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
    #[error("screenshot portal: {0}")]
    Portal(String),
    #[error("window list: {0}")]
    Windows(String),
    #[error("X11: {0}")]
    X11(String),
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
    /// the desktop's [`window_list::WindowSource`] is not needed.
    fn lists_windows(&self) -> bool {
        false
    }

    /// Start reading the live screens for recording (04) or scrolling capture (09). May ask
    /// the user first (portal dialog). Blocking: call it off the GUI thread. Dropping the
    /// result ends the cast.
    fn screencast(
        &self,
        screens: &[ScreenLayout],
        options: screencast::CastOptions,
    ) -> Result<Box<dyn screencast::Screencast>, CaptureError>;
}

/// Pick the backend for this session.
///
/// `RECAP_BACKEND=test` and the offscreen Qt platform (CI, the `--grab` check) get the test
/// pattern. Otherwise the session decides: on Linux (where `RECAP_BACKEND=portal|kwin|x11`
/// forces one) an X11 session reads the X server directly, KDE on Wayland gets KWin and
/// everything else the portal.
pub fn probe(runtime: tokio::runtime::Handle) -> Arc<dyn CaptureBackend> {
    let forced = std::env::var("RECAP_BACKEND").ok();
    match forced.as_deref() {
        Some("test") => Arc::new(test_pattern::TestBackend::from_env()),
        None if qt_platform() == QtPlatform::Offscreen => {
            Arc::new(test_pattern::TestBackend::from_env())
        }
        forced => session_backend(forced, runtime),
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
            frozen_screen(s, rect, image.crop(rect))
        })
        .collect();
    Ok(FrozenDesktop { screens })
}

/// Where each of Qt's screens lies in the backend's device pixels: the rect of the monitor
/// that `is_match` picks for it, else of the only monitor, else the screen's origin with its
/// size scaled.
fn match_screens<M>(
    screens: &[ScreenLayout],
    monitors: &[M],
    rect: impl Fn(&M) -> PxRect,
    is_match: impl Fn(&ScreenLayout, &M) -> bool,
) -> Vec<PxRect> {
    screens
        .iter()
        .map(|s| {
            monitors
                .iter()
                .find(|m| is_match(s, m))
                .or_else(|| (screens.len() == 1 && monitors.len() == 1).then(|| &monitors[0]))
                .map(&rect)
                .unwrap_or_else(|| {
                    PxRect::new(
                        s.logical.x,
                        s.logical.y,
                        s.scale.to_device(s.logical.width as f64).max(0) as u32,
                        s.scale.to_device(s.logical.height as f64).max(0) as u32,
                    )
                })
        })
        .collect()
}

/// How Windows monitors are matched: the monitor whose origin is the screen's logical origin
/// (Qt keeps it).
#[cfg(any(windows, test))]
fn same_origin(screen: &ScreenLayout, monitor: &PxRect) -> bool {
    monitor.origin() == screen.logical.origin()
}

/// Screen `layout`, frozen at `rect` of the backend's device space. A screen the image did
/// not cover (`None`: should not happen) gets a black frame rather than failing the whole
/// capture.
fn frozen_screen(layout: &ScreenLayout, rect: PxRect, frame: Option<Frame>) -> FrozenScreen {
    let frame = frame.unwrap_or_else(|| {
        Frame::filled(
            PxSize::new(rect.width.max(1), rect.height.max(1)),
            [0, 0, 0, 255],
        )
    });
    FrozenScreen {
        output: Output {
            name: layout.name.clone(),
            geometry: PxRect::from_origin_size(rect.origin(), frame.size()),
            scale: Scale(frame.width() as f64 / layout.logical.width.max(1) as f64),
        },
        frame,
    }
}

/// `rect` of BGRx rows `width` pixels wide, as RGBA; `None` unless it lies inside them.
pub(crate) fn bgrx_crop(data: &[u8], width: u32, rect: PxRect) -> Option<Frame> {
    let height = (data.len() / (width.max(1) as usize * 4)) as u32;
    if !PxRect::new(0, 0, width, height).contains_rect(&rect) {
        return None;
    }
    let mut px = Vec::with_capacity(rect.width as usize * rect.height as usize * 4);
    for y in rect.y..rect.bottom() {
        let start = (y as usize * width as usize + rect.x as usize) * 4;
        for p in data[start..start + rect.width as usize * 4]
            .as_chunks::<4>()
            .0
        {
            let [r, g, b] = screencast::PixelFormat::Bgrx.rgb(p);
            px.extend([r, g, b, 255]);
        }
    }
    Frame::new(rect.size(), px).ok()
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
    fn screens_are_cut_from_bgrx_as_rgba() {
        // 2×2 BGRx: pixel (x, y) has blue = 10y + x.
        let data = [0, 0, 0, 0, 1, 0, 0, 0, 10, 0, 0, 0, 11, 0, 0, 0];
        let f = bgrx_crop(&data, 2, PxRect::new(1, 0, 1, 2)).unwrap();
        assert_eq!(f.data(), [0, 0, 1, 255, 0, 0, 11, 255]);
        assert!(
            bgrx_crop(&data, 2, PxRect::new(1, 1, 2, 1)).is_none(),
            "outside"
        );
    }

    #[test]
    fn screens_match_monitors_by_origin_with_mixed_scales() {
        // A 150% laptop at the left, a 100% monitor right of it, both named after the same
        // model. Qt keeps native origins and scales sizes.
        let monitors = [
            PxRect::new(2880, 0, 1920, 1080),
            PxRect::new(0, 0, 2880, 1800),
        ];
        let screens = [
            layout("Generic", 0, 0, 1920, 1200, 1.5),
            layout("Generic", 2880, 0, 1920, 1080, 1.0),
        ];
        assert_eq!(
            match_screens(&screens, &monitors, |m| *m, same_origin),
            [
                PxRect::new(0, 0, 2880, 1800),
                PxRect::new(2880, 0, 1920, 1080)
            ]
        );
    }

    #[test]
    fn unmatched_screens_fall_back() {
        // One of each: whatever Qt says, it is that monitor.
        assert_eq!(
            match_screens(
                &[layout("A", 5, 5, 100, 100, 1.0)],
                &[PxRect::new(0, 0, 200, 200)],
                |m| *m,
                same_origin
            ),
            [PxRect::new(0, 0, 200, 200)]
        );
        // Otherwise the origin, with the size scaled.
        assert_eq!(
            match_screens(
                &[
                    layout("A", -1000, 0, 800, 600, 1.25),
                    layout("B", 0, 0, 100, 100, 1.0)
                ],
                &[PxRect::new(0, 0, 100, 100)],
                |m| *m,
                same_origin
            ),
            [
                PxRect::new(-1000, 0, 1000, 750),
                PxRect::new(0, 0, 100, 100)
            ]
        );
    }

    #[test]
    fn no_screens_is_an_error() {
        assert!(matches!(
            split_desktop(&coords(1, 1), &[]),
            Err(CaptureError::NoScreens)
        ));
    }
}
