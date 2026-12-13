//! A synthetic desktop for CI, the offscreen `--grab` check and development without a
//! portal (`RECAP_BACKEND=test`). `RECAP_TEST_IMAGE=shot.png` uses that image instead.
//!
//! Each screen gets a gradient wallpaper with a few fake windows, which
//! [`freeze`](CaptureBackend::freeze) reports, so snapping can be tried without compositor
//! support. The "Browser" window shows a long page under a fixed title bar; the live cast
//! scrolls it when [`AutoScroll`] turns the wheel over it (scrolling capture, FEATURES › 09).

use std::path::PathBuf;
use std::sync::Arc;
use std::sync::atomic::{AtomicBool, AtomicI64, Ordering};

use recap_core::{Frame, FrozenDesktop, FrozenScreen, Output, PxPoint, PxRect, PxSize};

use crate::screencast::{AutoScroll, CastOptions, Crop, CropSink, PixelFormat, Screencast};
use crate::{CaptureBackend, CaptureError, Frozen, ScreenLayout, WindowInfo, split_desktop};

#[derive(Default)]
pub struct TestBackend {
    image: Option<PathBuf>,
    /// How far the Browser's page is scrolled (device px), on every screen.
    scroll: Arc<AtomicI64>,
}

impl TestBackend {
    pub fn from_env() -> Self {
        Self {
            image: std::env::var_os("RECAP_TEST_IMAGE").map(PathBuf::from),
            ..Self::default()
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

/// The window whose content scrolls.
const BROWSER: usize = 1;

impl CaptureBackend for TestBackend {
    fn name(&self) -> &'static str {
        "test"
    }

    fn freeze(&self, screens: &[ScreenLayout]) -> Result<Frozen, CaptureError> {
        if screens.is_empty() {
            return Err(CaptureError::NoScreens);
        }
        if let Some(path) = &self.image {
            let image = Frame::from_png(&std::fs::read(path)?)?;
            return Ok(Frozen {
                desktop: split_desktop(&image, screens)?,
                windows: Vec::new(),
            });
        }

        let scroll = self.scroll.load(Ordering::Relaxed);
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
                let (frame, wins) = desktop(size, scroll);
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
        Ok(Frozen {
            desktop: FrozenDesktop { screens },
            windows,
        })
    }

    fn lists_windows(&self) -> bool {
        true
    }

    /// The test desktop, live: a square moves across it at 30 fps, and the Browser's page
    /// scrolls when asked to. There is no pointer to leave out.
    fn screencast(
        &self,
        screens: &[ScreenLayout],
        _options: CastOptions,
    ) -> Result<Box<dyn Screencast>, CaptureError> {
        let desktop = self.freeze(screens)?.desktop;
        let pages = match self.image {
            Some(_) => vec![None; desktop.screens.len()],
            None => desktop
                .screens
                .iter()
                .map(|s| Some(Arc::new(Page::new(s.frame.size()))))
                .collect(),
        };
        Ok(Box::new(TestCast::start(
            desktop,
            pages,
            self.scroll.clone(),
        )))
    }
}

/// A synthetic screencast for CI and development.
struct TestCast {
    sink: Arc<CropSink>,
    stop: Arc<AtomicBool>,
    thread: Option<std::thread::JoinHandle<()>>,
    scroller: Arc<TestScroll>,
}

impl TestCast {
    fn start(
        desktop: FrozenDesktop,
        pages: Vec<Option<Arc<Page>>>,
        scroll: Arc<AtomicI64>,
    ) -> Self {
        let sink = CropSink::new(desktop.screens.len());
        for (i, s) in desktop.screens.iter().enumerate() {
            sink.set_size(i, s.frame.size());
        }
        let stop = Arc::new(AtomicBool::new(false));
        let scroller = Arc::new(TestScroll {
            pages: pages.clone(),
            scroll: scroll.clone(),
        });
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
                            let page = pages.get(crop.screen).cloned().flatten();
                            if let Some(p) = &page {
                                p.draw(&mut data, f.width(), scroll.load(Ordering::Relaxed));
                            }
                            // A 60 px square sweeping across, so frames differ. It passes
                            // under the Browser, whose page must only change by scrolling.
                            let side = 60u32.min(f.width()).min(f.height());
                            let x0 = (n * 8) % (f.width() - side + 1);
                            let y0 = (f.height() - side) / 2;
                            let browser = page.map(|p| p.window);
                            for y in y0..y0 + side {
                                for x in x0..x0 + side {
                                    let p = PxPoint::new(x as i32, y as i32);
                                    if browser.is_some_and(|b| b.contains(p)) {
                                        continue;
                                    }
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
            scroller,
        }
    }
}

impl Screencast for TestCast {
    fn sizes(&self) -> Vec<Option<PxSize>> {
        self.sink.sizes()
    }
    fn set_crop(&self, crop: Option<Crop>) {
        self.sink.set_crop(crop);
    }
    fn latest(&self) -> Option<Arc<crate::screencast::VideoFrame>> {
        self.sink.latest()
    }
    fn auto_scroll(&self) -> Option<Arc<dyn AutoScroll>> {
        Some(self.scroller.clone())
    }
}

impl Drop for TestCast {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

/// The wheel over the test desktop: it scrolls the Browser's page when it is over it.
struct TestScroll {
    pages: Vec<Option<Arc<Page>>>,
    scroll: Arc<AtomicI64>,
}

impl AutoScroll for TestScroll {
    fn scroll(&self, screen: usize, at: PxPoint, steps: i32) -> Result<(), CaptureError> {
        let Some(page) = self.pages.get(screen).cloned().flatten() else {
            return Ok(());
        };
        if !page.window.contains(at) || page.covered.contains(at) {
            return Ok(());
        }
        let step = steps as i64 * page.notch();
        let mut now = self.scroll.load(Ordering::Relaxed);
        loop {
            let next = (now + step).clamp(0, page.max_scroll());
            match self
                .scroll
                .compare_exchange(now, next, Ordering::Relaxed, Ordering::Relaxed)
            {
                Ok(_) => break,
                Err(seen) => now = seen,
            }
        }
        Ok(())
    }
}

/// A fake window's rectangle on a screen of `size`.
fn window_rect(size: PxSize, k: usize) -> PxRect {
    let (fx, fy, fw, fh, ..) = WINDOWS[k];
    let (w, h) = (size.width.max(1) as f64, size.height.max(1) as f64);
    PxRect::new(
        (fx * w) as i32,
        (fy * h) as i32,
        (fw * w) as u32,
        (fh * h) as u32,
    )
}

/// The part of the Browser below its title bar, where the page shows.
fn browser_content(size: PxSize) -> PxRect {
    let r = window_rect(size, BROWSER);
    let bar = (r.height / 12).max(1);
    PxRect::new(r.x, r.y + bar as i32, r.width, r.height - bar)
}

/// The Browser's long page: blocks of text lines, coloured banners and code, five window
/// heights long. Rows differ from each other, as on a real page, so frames can be matched.
struct Page {
    /// The whole window (the wheel works anywhere over it).
    window: PxRect,
    /// Where the page shows: below the title bar.
    content: PxRect,
    /// The Terminal, which sits on top of part of it.
    covered: PxRect,
    unit: u32,
    height: u32,
    /// `content.width × height` RGBA.
    pixels: Vec<u8>,
}

impl Page {
    /// The Browser's page on a screen of `size`.
    fn new(size: PxSize) -> Self {
        let content = browser_content(size);
        let unit = page_unit(content);
        let height = content.height * 5;
        let row = content.width as usize * 4;
        let mut pixels = vec![0u8; row * height as usize];
        for (y, line) in pixels.chunks_exact_mut(row).enumerate() {
            page_row(y as u32, content.width, unit, line);
        }
        Self {
            window: window_rect(size, BROWSER),
            content,
            covered: window_rect(size, 0),
            unit,
            height,
            pixels,
        }
    }

    fn max_scroll(&self) -> i64 {
        (self.height - self.content.height) as i64
    }

    /// One notch of the wheel: about three lines of text.
    fn notch(&self) -> i64 {
        (self.unit * 9) as i64
    }

    /// Paint the page, scrolled by `scroll`, into a screen `width` pixels wide, except where
    /// the Terminal covers it.
    fn draw(&self, data: &mut [u8], width: u32, scroll: i64) {
        let scroll = scroll.clamp(0, self.max_scroll()) as usize;
        let c = self.content;
        let row = c.width as usize * 4;
        for y in 0..c.height as usize {
            let sy = c.y + y as i32;
            let src = &self.pixels[(scroll + y) * row..(scroll + y + 1) * row];
            let dst = (sy as usize * width as usize + c.x as usize) * 4;
            let Some(dst) = data.get_mut(dst..dst + row) else {
                continue;
            };
            let hidden = (self.covered.y..self.covered.bottom()).contains(&sy);
            for x in 0..c.width as usize {
                if hidden && (self.covered.x..self.covered.right()).contains(&(c.x + x as i32)) {
                    continue;
                }
                dst[x * 4..x * 4 + 4].copy_from_slice(&src[x * 4..x * 4 + 4]);
            }
        }
    }
}

fn page_unit(content: PxRect) -> u32 {
    (content.height / 40).max(3)
}

/// Row `y` of the Browser's page, `width` pixels of RGBA into `out`.
fn page_row(y: u32, width: u32, unit: u32, out: &mut [u8]) {
    let hash = |a: u32, b: u32| {
        let mut v = (a as u64) << 32 | b as u64;
        v = v.wrapping_mul(0x9e37_79b9_7f4a_7c15);
        (v ^ (v >> 29)) as u32
    };
    let paper = [250, 250, 252];
    for px in out.as_chunks_mut::<4>().0 {
        px.copy_from_slice(&[paper[0], paper[1], paper[2], 255]);
    }
    let margin = 2 * unit;
    let inner = width.saturating_sub(2 * margin);
    let mut fill = |x0: u32, x1: u32, rgb: [u8; 3]| {
        for x in x0.min(width)..x1.min(width) {
            let i = x as usize * 4;
            out[i..i + 3].copy_from_slice(&rgb);
        }
    };
    let block = 14 * unit;
    let (b, yy) = (y / block, y % block);
    match hash(b, 7) % 5 {
        // A coloured banner whose colour shifts row by row.
        0 if (unit..block - unit).contains(&yy) => {
            let t = (yy * 255 / block) as u8;
            let h = hash(b, 1);
            for x in margin..margin + inner {
                let s = (x * 255 / width.max(1)) as u8;
                let rgb = [
                    (h as u8 / 2).wrapping_add(t / 2).wrapping_add(s / 4),
                    90u8.wrapping_add(t / 3),
                    ((h >> 8) as u8 / 2).wrapping_add(s / 2),
                ];
                fill(x, x + 1, rgb);
            }
        }
        // A dark code block with coloured lines.
        1 if (unit..block - unit).contains(&yy) => {
            fill(margin, margin + inner, [22, 25, 34]);
            let line = (yy - unit) / (2 * unit);
            if (yy - unit) % (2 * unit) >= unit / 2 && (yy - unit) % (2 * unit) < unit + unit / 2 {
                let len = inner / 4 + hash(b * 31 + line, 3) % (inner / 2).max(1);
                let shade = 120 + ((yy * 13) % 60) as u8;
                fill(margin + unit, margin + unit + len, [shade, 214, 167]);
            }
        }
        // Paragraphs: lines of "words" whose ink varies a little row by row.
        _ => {
            let pitch = 3 * unit;
            let (line, ly) = (y / pitch, y % pitch);
            if !(unit..2 * unit).contains(&ly) || hash(line, 11) % 9 == 0 {
                return;
            }
            let shade = 60 + ((y * 37) % 40) as u8;
            let ink = [shade, shade + 4, shade + 16];
            let end = margin + inner * (6 + hash(line, 5) % 5) / 10;
            let mut x = margin;
            let mut word = 0;
            while x < end {
                let len = 3 * unit + hash(line * 97 + word, 9) % (6 * unit);
                fill(x, (x + len).min(end), ink);
                x += len + unit;
                word += 1;
            }
        }
    }
}

/// Draw one screen with the Browser's page scrolled by `scroll`. Returns the frame and its
/// windows (local device pixels, topmost first).
fn desktop(size: PxSize, scroll: i64) -> (Frame, Vec<(PxRect, String)>) {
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

    let fill = |px: &mut [u8], r: PxRect, rgb: [u8; 3]| {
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

    let panel = (h / 24).max(1);
    fill(
        &mut px,
        PxRect::new(0, (h - panel) as i32, w, panel),
        [18, 19, 24],
    );

    // Paint bottom-most window first.
    for (k, &(fx, fy, fw, fh, _, rgb)) in WINDOWS.iter().enumerate().rev() {
        let r = rect(fx, fy, fw, fh);
        fill(&mut px, r, rgb);
        let bar = (r.height / 12).max(1);
        fill(
            &mut px,
            PxRect::new(r.x, r.y, r.width, bar),
            [rgb[0] / 2 + 20, rgb[1] / 2 + 20, rgb[2] / 2 + 30],
        );
        if k == BROWSER {
            // The page. The Terminal, above it, is painted after.
            let content = browser_content(size);
            let unit = page_unit(content);
            let scroll = scroll.clamp(0, (content.height * 4) as i64) as u32;
            let mut line = vec![0u8; content.width as usize * 4];
            for y in 0..content.height {
                page_row(scroll + y, content.width, unit, &mut line);
                let sy = content.y + y as i32;
                for x in 0..content.width {
                    let sx = content.x + x as i32;
                    if sx < 0 || sy < 0 || sx >= w as i32 || sy >= h as i32 {
                        continue;
                    }
                    let i = ((sy as u32 * w + sx as u32) * 4) as usize;
                    px[i..i + 3].copy_from_slice(&line[x as usize * 4..x as usize * 4 + 3]);
                }
            }
            continue;
        }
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
            fill(&mut px, PxRect::new(r.x + bar as i32, ly, lw, line), ink);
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

    fn layout(w: u32, h: u32) -> ScreenLayout {
        ScreenLayout {
            name: "A".into(),
            logical: PxRect::new(0, 0, w, h),
            scale: Scale(1.0),
        }
    }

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
        let Frozen {
            desktop: d,
            windows: w,
        } = b.freeze(&screens).unwrap();
        assert_eq!(d.screens[0].frame.size(), PxSize::new(200, 100));
        assert_eq!(d.screens[1].frame.size(), PxSize::new(80, 60));
        assert_eq!(
            d.screens[1].output.geometry.origin(),
            recap_core::PxPoint::new(100, 0)
        );
        assert!(!w.is_empty());
        for win in &w {
            assert!(
                d.screens
                    .iter()
                    .any(|s| s.output.geometry.contains_rect(&win.rect)),
                "{} lies on a screen, in global device pixels",
                win.title
            );
        }
    }

    /// The live page matches what a freeze shows, and the wheel over it scrolls it.
    #[test]
    fn the_browser_page_scrolls_under_the_wheel() {
        let b = TestBackend::default();
        let screens = [layout(400, 300)];
        let cast = b.screencast(&screens, CastOptions::SCROLL).unwrap();
        let content = browser_content(PxSize::new(400, 300));
        let crop = Crop {
            screen: 0,
            rect: content,
        };
        cast.set_crop(Some(crop));
        let wait = |cast: &dyn Screencast| {
            for _ in 0..100 {
                if let Some(f) = cast.latest() {
                    return f;
                }
                std::thread::sleep(std::time::Duration::from_millis(10));
            }
            panic!("no frame");
        };
        let before = wait(&*cast);
        let frozen = b.freeze(&screens).unwrap().desktop.screens[0]
            .frame
            .crop(content)
            .unwrap();
        assert_eq!(before.to_rgba(), frozen.data(), "live and frozen agree");

        let auto = cast.auto_scroll().expect("the test desktop scrolls");
        // Outside the Browser: nothing moves.
        auto.scroll(0, PxPoint::new(395, 295), 1).unwrap();
        assert_eq!(b.scroll.load(Ordering::Relaxed), 0);
        let inside = PxPoint::new(content.x + 10, content.y + 10);
        auto.scroll(0, inside, 2).unwrap();
        let moved = b.scroll.load(Ordering::Relaxed);
        assert!(moved > 0);
        cast.set_crop(Some(crop));
        let after = wait(&*cast);
        // The page moved up by `moved` rows (compared left of the Terminal, which covers
        // its right edge lower down).
        let row = content.width as usize * 4;
        let open = (window_rect(PxSize::new(400, 300), 0).x - content.x) as usize * 4;
        for y in 0..4 {
            let at = |data: &[u8], y: usize| data[y * row..y * row + open].to_vec();
            assert_eq!(
                at(&after.data, y),
                at(&before.data, y + moved as usize),
                "row {y}"
            );
        }
        // Never past the end.
        auto.scroll(0, inside, 10_000).unwrap();
        let end = b.scroll.load(Ordering::Relaxed);
        auto.scroll(0, inside, 1).unwrap();
        assert_eq!(b.scroll.load(Ordering::Relaxed), end);
        auto.scroll(0, inside, -100_000).unwrap();
        assert_eq!(b.scroll.load(Ordering::Relaxed), 0);
    }
}
