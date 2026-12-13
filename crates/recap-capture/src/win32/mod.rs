//! Windows (docs/03-windows §04): the desktop is read with GDI, so there is no permission
//! dialog, and windows are listed with `EnumWindows` and DWM.
//!
//! - **Freeze:** one `BitBlt` of the whole virtual desktop ([`gdi`]), cut at each monitor's
//!   device rect. One call covers every monitor at the same instant.
//! - **Windows:** [`list`], topmost first, read just before the freeze.
//! - **Monitors:** matched to Qt's screens by origin, not by name ([`screen_rects`]): Qt names
//!   a Windows screen after the monitor's model, which two identical monitors share, while it
//!   keeps each screen's native origin as its logical origin.
//!
//! Device pixels are the physical pixels Windows reports to a per-monitor DPI-aware process,
//! which Qt makes Recap.
//!
//! - **Recording:** [`cast`], frames read when the recorder asks, from Desktop Duplication
//!   ([`dxgi`]) or else GDI, with the pointer drawn in.

mod cast;
mod dxgi;
mod gdi;
mod list;

use std::sync::Arc;

use recap_core::{FrozenDesktop, PxRect};
use windows_sys::Win32::Foundation::{LPARAM, RECT};
use windows_sys::Win32::Graphics::Gdi::{
    EnumDisplayMonitors, GetMonitorInfoW, HDC, HMONITOR, MONITORINFO,
};
use windows_sys::Win32::UI::WindowsAndMessaging::{
    GetSystemMetrics, SM_CXVIRTUALSCREEN, SM_CYVIRTUALSCREEN, SM_XVIRTUALSCREEN, SM_YVIRTUALSCREEN,
};
use windows_sys::core::BOOL;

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

    fn freeze(&self, screens: &[ScreenLayout]) -> Result<Frozen, CaptureError> {
        if screens.is_empty() {
            return Err(CaptureError::NoScreens);
        }
        // The windows first: the list is quick, and then it matches the image.
        let windows = list::windows();
        let desktop = virtual_desktop();
        let rects = screen_rects(screens, &monitors());
        let canvas = gdi::grab(desktop)?;
        let data = canvas.pixels();
        let screens = screens
            .iter()
            .zip(rects)
            .map(|(s, rect)| {
                let local = rect.translated(-desktop.x, -desktop.y);
                crate::frozen_screen(s, rect, crate::bgrx_crop(data, desktop.width, local))
            })
            .collect();
        Ok(Frozen {
            desktop: FrozenDesktop { screens },
            windows,
        })
    }

    fn lists_windows(&self) -> bool {
        true
    }

    fn screencast(
        &self,
        screens: &[ScreenLayout],
        options: crate::screencast::CastOptions,
    ) -> Result<Box<dyn crate::screencast::Screencast>, CaptureError> {
        let rects = screen_rects(screens, &monitors());
        let sink = crate::screencast::CropSink::new(rects.len());
        for (i, r) in rects.iter().enumerate() {
            sink.set_size(i, r.size());
        }
        let gdi_only = std::env::var_os("RECAP_WIN32_GDI").is_some_and(|v| v == "1");
        Ok(Box::new(cast::Win32Cast::new(
            sink,
            rects,
            gdi_only,
            !options.hide_cursor,
        )))
    }
}

fn to_rect(r: RECT) -> PxRect {
    ltrb(r.left, r.top, r.right, r.bottom)
}

/// A rectangle from its edges (`RECT`, in either binding crate).
fn ltrb(left: i32, top: i32, right: i32, bottom: i32) -> PxRect {
    PxRect::new(
        left,
        top,
        (right - left).max(0) as u32,
        (bottom - top).max(0) as u32,
    )
}

/// The bounding box of every monitor, in device pixels.
fn virtual_desktop() -> PxRect {
    // SAFETY: plain queries.
    let m = |i| unsafe { GetSystemMetrics(i) };
    PxRect::new(
        m(SM_XVIRTUALSCREEN),
        m(SM_YVIRTUALSCREEN),
        m(SM_CXVIRTUALSCREEN).max(0) as u32,
        m(SM_CYVIRTUALSCREEN).max(0) as u32,
    )
}

/// Each monitor's rect in device pixels.
fn monitors() -> Vec<PxRect> {
    unsafe extern "system" fn add(
        monitor: HMONITOR,
        _dc: HDC,
        _clip: *mut RECT,
        out: LPARAM,
    ) -> BOOL {
        // SAFETY: `out` is the Vec passed below, alive for the whole enumeration.
        let out = unsafe { &mut *(out as *mut Vec<PxRect>) };
        let mut info = MONITORINFO {
            cbSize: size_of::<MONITORINFO>() as u32,
            ..Default::default()
        };
        // SAFETY: `info` is a MONITORINFO with its size set.
        if unsafe { GetMonitorInfoW(monitor, &mut info) } != 0 {
            out.push(to_rect(info.rcMonitor));
        }
        1
    }
    let mut out: Vec<PxRect> = Vec::new();
    // SAFETY: the callback only writes to `out`, which outlives the call.
    unsafe {
        EnumDisplayMonitors(
            std::ptr::null_mut(),
            std::ptr::null(),
            Some(add),
            &mut out as *mut Vec<PxRect> as LPARAM,
        );
    }
    out
}

/// Where each of Qt's screens lies in device pixels: the monitor whose origin is the screen's
/// logical origin (Qt keeps it), else the only monitor, else the origin with the size scaled.
fn screen_rects(screens: &[ScreenLayout], monitors: &[PxRect]) -> Vec<PxRect> {
    screens
        .iter()
        .map(|s| {
            monitors
                .iter()
                .find(|m| m.origin() == s.logical.origin())
                .or_else(|| (screens.len() == 1 && monitors.len() == 1).then(|| &monitors[0]))
                .copied()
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

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::Scale;

    fn layout(name: &str, x: i32, y: i32, w: u32, h: u32, scale: f64) -> ScreenLayout {
        ScreenLayout {
            name: name.into(),
            logical: PxRect::new(x, y, w, h),
            scale: Scale(scale),
        }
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
            screen_rects(&screens, &monitors),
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
            screen_rects(
                &[layout("A", 5, 5, 100, 100, 1.0)],
                &[PxRect::new(0, 0, 200, 200)]
            ),
            [PxRect::new(0, 0, 200, 200)]
        );
        // Otherwise the origin, with the size scaled.
        assert_eq!(
            screen_rects(
                &[
                    layout("A", -1000, 0, 800, 600, 1.25),
                    layout("B", 0, 0, 100, 100, 1.0)
                ],
                &[PxRect::new(0, 0, 100, 100)]
            ),
            [
                PxRect::new(-1000, 0, 1000, 750),
                PxRect::new(0, 0, 100, 100)
            ]
        );
    }

    /// On this machine's real desktop: `cargo test -p recap-capture win32_live -- --ignored`.
    ///
    /// The freeze covers every monitor with an image that is not all black, and the list
    /// finds windows (at least the one running the test, or Explorer's).
    #[test]
    #[ignore = "reads the real desktop"]
    fn win32_live() {
        use windows_sys::Win32::UI::HiDpi::{
            DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, SetProcessDpiAwarenessContext,
        };
        // As Qt does in Recap.
        // SAFETY: a process-wide setting, made before any window exists.
        unsafe { SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2) };
        let monitors = monitors();
        assert!(!monitors.is_empty());
        let screens: Vec<ScreenLayout> = monitors
            .iter()
            .enumerate()
            .map(|(i, m)| layout(&format!("screen {i}"), m.x, m.y, m.width, m.height, 1.0))
            .collect();
        let frozen = Win32Backend.freeze(&screens).unwrap();
        for (s, m) in frozen.desktop.screens.iter().zip(&monitors) {
            assert_eq!(s.output.geometry, *m);
            assert!(
                s.frame.data().chunks(4).any(|p| p[..3] != [0, 0, 0]),
                "{} is all black",
                s.output.name
            );
        }
        if let Some(dir) = std::env::var_os("RECAP_LIVE_OUT") {
            for (i, s) in frozen.desktop.screens.iter().enumerate() {
                let png = std::path::Path::new(&dir).join(format!("screen-{i}.png"));
                std::fs::write(png, s.frame.to_png().unwrap()).unwrap();
            }
        }
        eprintln!("{} windows:", frozen.windows.len());
        for w in &frozen.windows {
            eprintln!("  {:?} {:?}", w.rect, w.title);
        }
    }

    /// Recording reads the same pixels with Desktop Duplication as with GDI, and keeps
    /// giving frames of a still screen.
    /// `cargo test -p recap-capture win32_live -- --ignored --nocapture`
    #[test]
    #[ignore = "reads the real desktop"]
    fn win32_live_cast() {
        use crate::screencast::{Crop, CropSink, Screencast};
        use windows_sys::Win32::UI::HiDpi::{
            DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2, SetProcessDpiAwarenessContext,
        };
        // SAFETY: a process-wide setting, made before any window exists.
        unsafe { SetProcessDpiAwarenessContext(DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2) };
        let monitors = monitors();
        let m = monitors[0];
        let rect = PxRect::new(
            m.width as i32 / 4,
            m.height as i32 / 4,
            m.width / 2,
            m.height / 2,
        );
        let mut frames = Vec::new();
        for gdi_only in [false, true] {
            let cast = cast::Win32Cast::new(CropSink::new(1), vec![m], gdi_only, true);
            cast.set_crop(Some(Crop { screen: 0, rect }));
            let start = std::time::Instant::now();
            let mut last = None;
            for _ in 0..30 {
                last = cast.latest();
                assert!(last.is_some(), "a frame every time (gdi only: {gdi_only})");
            }
            let each = start.elapsed() / 30;
            eprintln!(
                "gdi only: {gdi_only}: {each:?} a frame of {}x{}",
                rect.width, rect.height
            );
            let f = last.unwrap();
            assert_eq!(f.size, rect.size());
            assert!(
                f.data.chunks(4).any(|p| p[..3] != [0, 0, 0]),
                "not all black"
            );
            frames.push(f);
        }
        let same = frames[0]
            .data
            .chunks(4)
            .zip(frames[1].data.chunks(4))
            .filter(|(a, b)| a[..3] == b[..3])
            .count();
        let share = same as f64 / (rect.width * rect.height) as f64;
        eprintln!("{:.2}% of pixels the same both ways", share * 100.0);
        assert!(share > 0.95);
    }
}
