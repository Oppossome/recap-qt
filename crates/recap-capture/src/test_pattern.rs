//! A synthetic desktop for CI, the offscreen `--grab` check and development without a
//! portal (`RECAP_BACKEND=test`). `RECAP_TEST_IMAGE=shot.png` uses that image instead.
//!
//! Each screen gets a gradient wallpaper with a few fake windows, which [`windows`]
//! reports, so snapping can be tried without compositor support.
//!
//! [`windows`]: CaptureBackend::windows

use std::path::PathBuf;
use std::sync::Mutex;

use recap_core::{Frame, FrozenDesktop, FrozenScreen, Output, PxRect, PxSize};

use crate::{CaptureBackend, CaptureError, ScreenLayout, WindowInfo, split_desktop};

#[derive(Default)]
pub struct TestBackend {
    image: Option<PathBuf>,
    /// Windows of the last freeze, in global device pixels.
    windows: Mutex<Vec<WindowInfo>>,
}

impl TestBackend {
    pub fn from_env() -> Self {
        Self {
            image: std::env::var_os("RECAP_TEST_IMAGE").map(PathBuf::from),
            windows: Mutex::default(),
        }
    }
}

/// A fake window as fractions of the screen: (x, y, w, h, title, colour).
type FakeWindow = (f64, f64, f64, f64, &'static str, [u8; 3]);

/// Topmost first.
const WINDOWS: &[FakeWindow] = &[
    (0.52, 0.18, 0.36, 0.42, "Terminal", [30, 32, 40]),
    (0.08, 0.10, 0.50, 0.62, "Browser", [236, 238, 243]),
    (0.30, 0.55, 0.40, 0.33, "Files", [52, 56, 70]),
];

impl CaptureBackend for TestBackend {
    fn name(&self) -> &'static str {
        "test"
    }

    fn freeze(&self, screens: &[ScreenLayout]) -> Result<FrozenDesktop, CaptureError> {
        if screens.is_empty() {
            return Err(CaptureError::NoScreens);
        }
        if let Some(path) = &self.image {
            let image = Frame::from_png(&std::fs::read(path)?)?;
            *self.windows.lock().unwrap() = Vec::new();
            return split_desktop(&image, screens);
        }

        let mut windows = Vec::new();
        let screens = screens
            .iter()
            .map(|s| {
                let size = PxSize::new(
                    (s.logical.width as f64 * s.scale.0).round() as u32,
                    (s.logical.height as f64 * s.scale.0).round() as u32,
                );
                let origin = s
                    .scale
                    .point_to_device(s.logical.x as f64, s.logical.y as f64);
                let (frame, wins) = desktop(size);
                windows.extend(wins.into_iter().map(|(rect, title)| WindowInfo {
                    title,
                    rect: rect.translated(origin.x, origin.y),
                }));
                FrozenScreen {
                    output: Output {
                        name: s.name.clone(),
                        geometry: PxRect::from_origin_size(origin, size),
                        scale: s.scale,
                    },
                    frame,
                }
            })
            .collect();
        *self.windows.lock().unwrap() = windows;
        Ok(FrozenDesktop { screens })
    }

    fn windows(&self) -> Result<Vec<WindowInfo>, CaptureError> {
        Ok(self.windows.lock().unwrap().clone())
    }

    /// The test desktop, live: a square moves across it at 30 fps.
    fn screencast(
        &self,
        screens: &[ScreenLayout],
    ) -> Result<Box<dyn crate::screencast::Screencast>, CaptureError> {
        let desktop = self.freeze(screens)?;
        Ok(Box::new(TestCast::start(desktop)))
    }
}

/// A synthetic screencast for CI and development.
struct TestCast {
    sink: std::sync::Arc<crate::screencast::CropSink>,
    stop: std::sync::Arc<std::sync::atomic::AtomicBool>,
    thread: Option<std::thread::JoinHandle<()>>,
}

impl TestCast {
    fn start(desktop: FrozenDesktop) -> Self {
        use crate::screencast::{CropSink, PixelFormat};
        use std::sync::atomic::{AtomicBool, Ordering};
        let sink = CropSink::new(desktop.screens.len());
        for (i, s) in desktop.screens.iter().enumerate() {
            sink.set_size(i, s.frame.size());
        }
        let stop = std::sync::Arc::new(AtomicBool::new(false));
        let thread = std::thread::Builder::new()
            .name("recap-testcast".into())
            .spawn({
                let (sink, stop) = (sink.clone(), stop.clone());
                move || {
                    let mut n: u32 = 0;
                    while !stop.load(Ordering::Relaxed) {
                        if let Some(crop) = sink.crop()
                            && let Some(screen) = desktop.screens.get(crop.screen)
                        {
                            let f = &screen.frame;
                            let mut data = f.data().to_vec();
                            // A 60 px square sweeping across, so frames differ.
                            let side = 60u32.min(f.width()).min(f.height());
                            let x0 = (n * 8) % (f.width() - side + 1);
                            let y0 = (f.height() - side) / 2;
                            for y in y0..y0 + side {
                                for x in x0..x0 + side {
                                    let i = y as usize * f.stride() + x as usize * 4;
                                    data[i..i + 4].copy_from_slice(&[255, 77, 94, 255]);
                                }
                            }
                            sink.offer(crop.screen, f.size(), f.stride(), PixelFormat::Rgba, &data);
                            n = n.wrapping_add(1);
                        }
                        std::thread::sleep(std::time::Duration::from_millis(33));
                    }
                }
            })
            .expect("test screencast thread");
        Self {
            sink,
            stop,
            thread: Some(thread),
        }
    }
}

impl crate::screencast::Screencast for TestCast {
    fn sizes(&self) -> Vec<Option<PxSize>> {
        self.sink.sizes()
    }
    fn set_crop(&self, crop: Option<crate::screencast::Crop>) {
        self.sink.set_crop(crop);
    }
    fn latest(&self) -> Option<std::sync::Arc<crate::screencast::VideoFrame>> {
        self.sink.latest()
    }
}

impl Drop for TestCast {
    fn drop(&mut self) {
        self.stop.store(true, std::sync::atomic::Ordering::Relaxed);
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

/// Draw one screen. Returns the frame and its windows (local device pixels, topmost first).
fn desktop(size: PxSize) -> (Frame, Vec<(PxRect, String)>) {
    let (w, h) = (size.width.max(1), size.height.max(1));
    let mut px = vec![0u8; (w * h * 4) as usize];

    // Wallpaper: diagonal violet → blue gradient.
    for y in 0..h {
        for x in 0..w {
            let t = (x as f64 / w as f64 + y as f64 / h as f64) / 2.0;
            let i = ((y * w + x) * 4) as usize;
            px[i] = (60.0 + 40.0 * (1.0 - t)) as u8;
            px[i + 1] = (40.0 + 50.0 * t) as u8;
            px[i + 2] = (120.0 + 80.0 * t) as u8;
            px[i + 3] = 255;
        }
    }

    let mut fill = |r: PxRect, rgb: [u8; 3]| {
        let Some(r) = r.intersect(&PxRect::new(0, 0, w, h)) else {
            return;
        };
        for y in r.y..r.bottom() {
            for x in r.x..r.right() {
                let i = ((y as u32 * w + x as u32) * 4) as usize;
                px[i..i + 3].copy_from_slice(&rgb);
            }
        }
    };

    let rect = |fx: f64, fy: f64, fw: f64, fh: f64| {
        PxRect::new(
            (fx * w as f64) as i32,
            (fy * h as f64) as i32,
            (fw * w as f64) as u32,
            (fh * h as f64) as u32,
        )
    };

    // Panel along the bottom.
    let panel = (h / 24).max(1);
    fill(PxRect::new(0, (h - panel) as i32, w, panel), [18, 19, 24]);

    // Paint bottom-most window first.
    for &(fx, fy, fw, fh, _, rgb) in WINDOWS.iter().rev() {
        let r = rect(fx, fy, fw, fh);
        fill(r, rgb);
        let bar = (r.height / 12).max(1);
        fill(
            PxRect::new(r.x, r.y, r.width, bar),
            [rgb[0] / 2 + 20, rgb[1] / 2 + 20, rgb[2] / 2 + 30],
        );
        // Some "text" lines.
        let line = (bar / 3).max(1);
        for k in 0..6u32 {
            let ly = r.y + (bar * 2 + k * line * 3) as i32;
            let lw = r.width * (5 + (k * 7) % 4) / 12;
            let ink = if rgb[0] > 128 {
                [70, 74, 90]
            } else {
                [170, 176, 190]
            };
            fill(PxRect::new(r.x + bar as i32, ly, lw, line), ink);
        }
    }

    let windows = WINDOWS
        .iter()
        .map(|&(fx, fy, fw, fh, title, _)| (rect(fx, fy, fw, fh), title.to_owned()))
        .collect();
    (
        Frame::new(PxSize::new(w, h), px).expect("sized above"),
        windows,
    )
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::Scale;

    #[test]
    fn frames_match_device_size_and_windows_are_global() {
        let b = TestBackend::default();
        let screens = [
            ScreenLayout {
                name: "A".into(),
                logical: PxRect::new(0, 0, 100, 50),
                scale: Scale(2.0),
            },
            ScreenLayout {
                name: "B".into(),
                logical: PxRect::new(100, 0, 80, 60),
                scale: Scale(1.0),
            },
        ];
        let d = b.freeze(&screens).unwrap();
        assert_eq!(d.screens[0].frame.size(), PxSize::new(200, 100));
        assert_eq!(d.screens[1].frame.size(), PxSize::new(80, 60));
        assert_eq!(
            d.screens[1].output.geometry.origin(),
            recap_core::PxPoint::new(100, 0)
        );
        let w = b.windows().unwrap();
        assert_eq!(w.len(), 6);
        assert_eq!(w[0].title, "Terminal");
        assert!(d.screens[1].output.geometry.contains_rect(&w[3].rect));
    }
}
