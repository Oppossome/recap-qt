//! Live capture for recording (FEATURES › 04) and scrolling capture (09).
//!
//! A [`Screencast`] delivers frames of the screens it was allowed to see. Only one region of
//! one screen is wanted at a time (the recording area, the region being scrolled), so
//! backends copy just that region out of each incoming frame ([`CropSink`]); the recorder or
//! the stitcher takes the newest one whenever it needs a frame. Where the backend can send
//! input, a cast also offers [`AutoScroll`].

use recap_core::sync::MutexExt;
use std::sync::{Arc, Mutex};

use recap_core::{PxPoint, PxRect, PxSize};

use crate::CaptureError;

pub use recap_core::{PixelFormat, VideoFrame};

/// The part of the screens to deliver: `rect` (device px) of screen `screen`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct Crop {
    pub screen: usize,
    pub rect: PxRect,
}

pub trait Screencast: Send + Sync {
    /// Frame size of each screen being cast (same order as the layout given to
    /// [`CaptureBackend::screencast`](crate::CaptureBackend::screencast)); `None` for screens
    /// that are not cast, or whose first frame has not arrived yet.
    fn sizes(&self) -> Vec<Option<PxSize>>;
    /// Start (or stop, with `None`) delivering a region.
    fn set_crop(&self, crop: Option<Crop>);
    /// The newest frame of the region since it was set. May block while it reads one (X11
    /// grabs each frame when asked), so call it from the recorder's thread, not the GUI.
    fn latest(&self) -> Option<Arc<VideoFrame>>;
    /// Scroll input for Auto-scroll (FEATURES › 09), when this cast can send it.
    fn auto_scroll(&self) -> Option<Arc<dyn AutoScroll>> {
        None
    }
}

/// What a cast is for.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub struct CastOptions {
    /// Leave the pointer out of the frames. Scrolling capture: the pointer sits over the page
    /// and changes between frames, so it must not be stitched in.
    pub hide_cursor: bool,
    /// Also ask for scroll input ([`Screencast::auto_scroll`]). On Wayland that is the
    /// RemoteDesktop portal, one more permission in the same dialog.
    pub scroll_input: bool,
}

impl CastOptions {
    /// Recording (04): the pointer is part of the video.
    pub const RECORD: CastOptions = CastOptions {
        hide_cursor: false,
        scroll_input: false,
    };
    /// Scrolling capture (09).
    pub const SCROLL: CastOptions = CastOptions {
        hide_cursor: true,
        scroll_input: true,
    };
}

/// Sends the mouse wheel to whatever is under a point: Auto-scroll (FEATURES › 09).
pub trait AutoScroll: Send + Sync {
    /// Move the pointer to `at` (device px of cast screen `screen`, as in [`Crop`]) and turn
    /// the wheel by `steps` notches: positive scrolls the page down.
    fn scroll(&self, screen: usize, at: PxPoint, steps: i32) -> Result<(), CaptureError>;
}

/// What backends share: the wanted region, the newest crop and the stream sizes.
#[derive(Debug, Default)]
pub struct CropSink {
    crop: Mutex<Option<Crop>>,
    latest: Mutex<Option<Arc<VideoFrame>>>,
    sizes: Mutex<Vec<Option<PxSize>>>,
}

impl CropSink {
    pub fn new(screens: usize) -> Arc<Self> {
        Arc::new(Self {
            sizes: Mutex::new(vec![None; screens]),
            ..Self::default()
        })
    }

    pub fn sizes(&self) -> Vec<Option<PxSize>> {
        self.sizes.locked().clone()
    }

    pub fn set_size(&self, screen: usize, size: PxSize) {
        if let Some(s) = self.sizes.locked().get_mut(screen) {
            *s = Some(size);
        }
    }

    pub fn set_crop(&self, crop: Option<Crop>) {
        *self.crop.locked() = crop;
        *self.latest.locked() = None;
    }

    pub fn crop(&self) -> Option<Crop> {
        *self.crop.locked()
    }

    pub fn latest(&self) -> Option<Arc<VideoFrame>> {
        self.latest.locked().clone()
    }

    /// A whole frame of `screen` arrived: keep the wanted region of it.
    ///
    /// `data` holds `size.height` rows of `stride` bytes.
    pub fn offer(
        &self,
        screen: usize,
        size: PxSize,
        stride: usize,
        format: PixelFormat,
        data: &[u8],
    ) {
        let whole = PxRect::new(0, 0, size.width, size.height);
        self.offer_at(screen, whole, stride, format, data);
    }

    /// Part of a frame of `screen` arrived: `data` holds `at.height` rows of `stride` bytes
    /// showing `at` (device px of that screen). Keep the wanted region of it.
    pub fn offer_at(
        &self,
        screen: usize,
        at: PxRect,
        stride: usize,
        format: PixelFormat,
        data: &[u8],
    ) {
        let Some(crop) = self.crop().filter(|c| c.screen == screen) else {
            return;
        };
        let Some(r) = crop.rect.intersect(&at) else {
            return;
        };
        let (w, h) = (crop.rect.width as usize, crop.rect.height as usize);
        let packed = w * 4;
        // Exactly the region, rows packed (an X11 grab): one copy, no black fill first.
        if r == crop.rect && at == crop.rect && stride == packed && data.len() >= packed * h {
            *self.latest.locked() = Some(Arc::new(VideoFrame {
                size: crop.rect.size(),
                format,
                data: data[..packed * h].to_vec(),
            }));
            return;
        }
        // Keep the requested size: the region may poke out of a frame of a different size
        // (resolution change); the rest stays black.
        let mut out = vec![0u8; w * h * 4];
        let (ox, oy) = ((r.x - crop.rect.x) as usize, (r.y - crop.rect.y) as usize);
        let (sx, sy) = ((r.x - at.x) as usize, (r.y - at.y) as usize);
        let row = r.width as usize * 4;
        for y in 0..r.height as usize {
            let src = (sy + y) * stride + sx * 4;
            let dst = (oy + y) * w * 4 + ox * 4;
            if src + row <= data.len() {
                out[dst..dst + row].copy_from_slice(&data[src..src + row]);
            }
        }
        *self.latest.locked() = Some(Arc::new(VideoFrame {
            size: crop.rect.size(),
            format,
            data: out,
        }));
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn only_the_region_is_kept() {
        let sink = CropSink::new(2);
        // 4×2 BGRx frame, pixel value = x + 10*y in every byte.
        let mut data = Vec::new();
        for y in 0..2u8 {
            for x in 0..4u8 {
                data.extend([x + 10 * y; 4]);
            }
            data.extend([99; 4]); // row padding: stride is 5 pixels
        }
        sink.offer(0, PxSize::new(4, 2), 20, PixelFormat::Bgrx, &data);
        assert!(sink.latest().is_none(), "no region yet");
        sink.set_crop(Some(Crop {
            screen: 0,
            rect: PxRect::new(1, 0, 2, 2),
        }));
        sink.offer(1, PxSize::new(4, 2), 20, PixelFormat::Bgrx, &data);
        assert!(sink.latest().is_none(), "other screen");
        sink.offer(0, PxSize::new(4, 2), 20, PixelFormat::Bgrx, &data);
        let f = sink.latest().unwrap();
        assert_eq!(f.size, PxSize::new(2, 2));
        assert_eq!(f.data, [[1; 4], [2; 4], [11; 4], [12; 4]].concat());
    }

    #[test]
    fn an_exact_region_is_taken_as_is() {
        let sink = CropSink::new(1);
        let rect = PxRect::new(5, 6, 2, 1);
        sink.set_crop(Some(Crop { screen: 0, rect }));
        sink.offer_at(0, rect, 8, PixelFormat::Bgrx, &[1, 2, 3, 4, 5, 6, 7, 8]);
        assert_eq!(sink.latest().unwrap().data, [1, 2, 3, 4, 5, 6, 7, 8]);
    }

    #[test]
    fn rgba_conversion() {
        let f = VideoFrame {
            size: PxSize::new(1, 1),
            format: PixelFormat::Bgrx,
            data: vec![1, 2, 3, 0],
        };
        assert_eq!(f.to_rgba(), [3, 2, 1, 255]);
    }
}
