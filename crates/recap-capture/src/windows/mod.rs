//! Window lists for snapping (architecture §04 › Window snapping).
//!
//! Wayland has no generic way to list windows, so each desktop gets its own
//! [`WindowSource`]: Sway and Hyprland through their IPC sockets, KDE through a KWin script.
//! Elsewhere (stock GNOME) there is none and snapping stays off.
//!
//! This is separate from [`CaptureBackend`](crate::CaptureBackend) because the two come from
//! different places: on KDE the portal takes the screenshot but KWin knows the windows.
//! Sources report **logical** coordinates; [`to_device`] maps them onto the frozen screens.

#[cfg(target_os = "linux")]
mod hyprland;
#[cfg(target_os = "linux")]
mod kwin;
#[cfg(target_os = "linux")]
mod sway;

use std::sync::Arc;
use std::time::Instant;

use recap_core::{FrozenDesktop, PxRect};

use crate::{CaptureError, ScreenLayout, WindowInfo};

/// A window as the compositor reports it: global **logical** coordinates.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct ListedWindow {
    pub title: String,
    pub rect: PxRect,
}

pub trait WindowSource: Send + Sync {
    /// Short name for logs: `sway`, `hyprland`, `kwin`.
    fn name(&self) -> &'static str;

    /// Visible top-level windows, topmost first. Gives up at `deadline`.
    ///
    /// Blocking: call it off the GUI thread.
    fn windows(&self, deadline: Instant) -> Result<Vec<ListedWindow>, CaptureError>;
}

/// The desktops Recap talks to directly. Also used to bind global shortcuts.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Desktop {
    Sway,
    Hyprland,
    Kde,
}

/// Which desktop this session runs, from the environment.
pub fn detect() -> Option<Desktop> {
    let env = |k| std::env::var_os(k).is_some_and(|v| !v.is_empty());
    if env("SWAYSOCK") {
        Some(Desktop::Sway)
    } else if env("HYPRLAND_INSTANCE_SIGNATURE") {
        Some(Desktop::Hyprland)
    } else if desktop_is("KDE") {
        Some(Desktop::Kde)
    } else {
        None
    }
}

/// Whether `$XDG_CURRENT_DESKTOP` (a `:`-separated list, e.g. `ubuntu:GNOME`) names `name`.
pub fn desktop_is(name: &str) -> bool {
    std::env::var("XDG_CURRENT_DESKTOP")
        .is_ok_and(|d| d.split(':').any(|p| p.eq_ignore_ascii_case(name)))
}

/// The window source for this session, if the desktop has one.
#[cfg(target_os = "linux")]
pub fn probe(runtime: tokio::runtime::Handle) -> Option<Arc<dyn WindowSource>> {
    Some(match detect()? {
        Desktop::Sway => Arc::new(sway::SwaySource::from_env()?),
        Desktop::Hyprland => Arc::new(hyprland::HyprlandSource::from_env()?),
        Desktop::Kde => Arc::new(kwin::KWinSource::new(runtime)),
    })
}

/// On Windows the capture backend lists the windows itself.
#[cfg(windows)]
pub fn probe(_runtime: tokio::runtime::Handle) -> Option<Arc<dyn WindowSource>> {
    None
}

/// Place logical windows on the frozen screens, in global device pixels (the space of
/// [`recap_core::Output::geometry`]). Each window is mapped with the screen that holds its
/// centre, as the backend laid that screen out; windows on no screen are dropped. Order
/// is kept.
///
/// `screens` are the layouts the desktop was frozen with, in the same order.
pub fn to_device(
    windows: &[ListedWindow],
    screens: &[ScreenLayout],
    desktop: &FrozenDesktop,
) -> Vec<WindowInfo> {
    windows
        .iter()
        .filter(|w| w.rect.width > 0 && w.rect.height > 0)
        .filter_map(|w| {
            let cx = w.rect.x + (w.rect.width / 2) as i32;
            let cy = w.rect.y + (w.rect.height / 2) as i32;
            let (layout, frozen) = screens.iter().zip(&desktop.screens).find(|(l, _)| {
                (l.logical.x..l.logical.right()).contains(&cx)
                    && (l.logical.y..l.logical.bottom()).contains(&cy)
            })?;
            let g = frozen.output.geometry;
            let kx = g.width as f64 / layout.logical.width.max(1) as f64;
            let ky = g.height as f64 / layout.logical.height.max(1) as f64;
            let x0 = g.x as f64 + (w.rect.x - layout.logical.x) as f64 * kx;
            let y0 = g.y as f64 + (w.rect.y - layout.logical.y) as f64 * ky;
            let x1 = g.x as f64 + (w.rect.right() - layout.logical.x) as f64 * kx;
            let y1 = g.y as f64 + (w.rect.bottom() - layout.logical.y) as f64 * ky;
            let (x0, y0) = (x0.round() as i32, y0.round() as i32);
            Some(WindowInfo {
                title: w.title.clone(),
                rect: PxRect::new(
                    x0,
                    y0,
                    (x1.round() as i32 - x0).max(0) as u32,
                    (y1.round() as i32 - y0).max(0) as u32,
                ),
            })
        })
        .collect()
}

/// Time left until `deadline`, or a timeout error.
#[cfg(target_os = "linux")]
fn remaining(deadline: Instant) -> Result<std::time::Duration, CaptureError> {
    let left = deadline.saturating_duration_since(Instant::now());
    if left.is_zero() {
        Err(CaptureError::Windows("timed out".into()))
    } else {
        Ok(left)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::{Frame, FrozenScreen, Output, PxSize, Scale};

    fn layout(x: i32, y: i32, w: u32, h: u32, scale: f64) -> ScreenLayout {
        ScreenLayout {
            name: String::new(),
            logical: PxRect::new(x, y, w, h),
            scale: Scale(scale),
        }
    }

    fn frozen(geometry: PxRect, scale: f64) -> FrozenScreen {
        FrozenScreen {
            output: Output {
                name: String::new(),
                geometry,
                scale: Scale(scale),
            },
            frame: Frame::filled(PxSize::new(1, 1), [0, 0, 0, 255]),
        }
    }

    fn win(title: &str, x: i32, y: i32, w: u32, h: u32) -> ListedWindow {
        ListedWindow {
            title: title.into(),
            rect: PxRect::new(x, y, w, h),
        }
    }

    #[test]
    fn windows_map_through_their_screens_scale_and_placement() {
        // Left: 1920×1080 at 1×. Right: 1280×720 logical at 2×, placed at 1920 in the
        // backend's device space (as the test backend and portal image would).
        let screens = [
            layout(0, 0, 1920, 1080, 1.0),
            layout(1920, 0, 1280, 720, 2.0),
        ];
        let desktop = FrozenDesktop {
            screens: vec![
                frozen(PxRect::new(0, 0, 1920, 1080), 1.0),
                frozen(PxRect::new(1920, 0, 2560, 1440), 2.0),
            ],
        };
        let out = to_device(
            &[
                win("left", 100, 50, 800, 600),
                win("right", 2020, 100, 400, 300),
                win("nowhere", 5000, 5000, 10, 10),
                win("empty", 10, 10, 0, 10),
            ],
            &screens,
            &desktop,
        );
        assert_eq!(
            out,
            [
                WindowInfo {
                    title: "left".into(),
                    rect: PxRect::new(100, 50, 800, 600)
                },
                WindowInfo {
                    title: "right".into(),
                    rect: PxRect::new(1920 + 200, 200, 800, 600)
                },
            ]
        );
    }

    #[test]
    fn a_window_across_two_screens_follows_its_centre() {
        let screens = [
            layout(0, 0, 1000, 1000, 1.0),
            layout(1000, 0, 1000, 1000, 2.0),
        ];
        let desktop = FrozenDesktop {
            screens: vec![
                frozen(PxRect::new(0, 0, 1000, 1000), 1.0),
                frozen(PxRect::new(1000, 0, 2000, 2000), 2.0),
            ],
        };
        // Centre at x = 1100: the right screen.
        let out = to_device(&[win("w", 900, 0, 400, 100)], &screens, &desktop);
        assert_eq!(out[0].rect, PxRect::new(800, 0, 800, 200));
    }
}
