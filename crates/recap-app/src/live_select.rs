//! Choosing an area on the live screens, shared by recording (04) and scrolling capture (09):
//! one [`RegionSelect`] per shared screen, the windows on it for snapping, and the window
//! that was under the pointer when a drag began (a click means that window).

use recap_core::selection::{Phase, RegionSelect, SnapWindow};
use recap_core::{PxPoint, PxRect, PxSize};

#[derive(Debug, Clone, Default)]
pub struct LiveSelect {
    /// One per screen; `None` for screens that are not shared.
    selects: Vec<Option<RegionSelect>>,
    scales: Vec<f64>,
    /// The window under the pointer when the drag began.
    press_window: Option<PxRect>,
}

/// A drag that ended.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Dragged {
    pub rect: PxRect,
    /// The window under the pointer when it began.
    pub window: Option<PxRect>,
    /// The whole screen.
    pub bounds: PxRect,
    /// Device pixels per logical pixel of the screen.
    pub scale: f64,
}

impl Dragged {
    /// Smaller than `w × h` logical px: a click more than a drag.
    pub fn is_small(&self, w: f64, h: f64) -> bool {
        self.rect.width < (w * self.scale) as u32 || self.rect.height < (h * self.scale) as u32
    }
}

impl LiveSelect {
    /// The screens are shared. `sizes[i]` is the frame size of screen `i` (`None`: not
    /// shared), `scales[i]` its device pixels per logical pixel, `windows[i]` the windows on
    /// it in its device pixels.
    pub fn new(sizes: &[Option<PxSize>], scales: &[f64], windows: Vec<Vec<SnapWindow>>) -> Self {
        let mut windows = windows.into_iter();
        Self {
            selects: sizes
                .iter()
                .zip(scales)
                .map(|(size, &scale)| {
                    let w = windows.next().unwrap_or_default();
                    size.map(|s| RegionSelect::new(PxRect::new(0, 0, s.width, s.height), scale, w))
                })
                .collect(),
            scales: scales.to_vec(),
            press_window: None,
        }
    }

    /// Device pixels per logical pixel of a shared screen.
    pub fn scale(&self, screen: usize) -> Option<f64> {
        self.is_shared(screen)
            .then(|| self.scales.get(screen).copied())
            .flatten()
    }

    pub fn is_shared(&self, screen: usize) -> bool {
        self.selects.get(screen).is_some_and(Option::is_some)
    }

    pub fn select(&self, screen: usize) -> Option<&RegionSelect> {
        self.selects.get(screen)?.as_ref()
    }

    fn select_mut(&mut self, screen: usize) -> Option<&mut RegionSelect> {
        self.selects.get_mut(screen)?.as_mut()
    }

    /// The whole of a shared screen.
    pub fn bounds(&self, screen: usize) -> Option<PxRect> {
        self.select(screen).map(RegionSelect::bounds)
    }

    /// The screen with the area: `region`'s when one is chosen, else the one being dragged.
    pub fn active_screen(&self, region: Option<(usize, PxRect)>) -> Option<usize> {
        region.map(|(s, _)| s).or_else(|| self.dragging_screen())
    }

    /// The screen where an area is being dragged.
    pub fn dragging_screen(&self) -> Option<usize> {
        self.selects
            .iter()
            .position(|s| s.as_ref().is_some_and(|s| s.is_dragging()))
    }

    /// Whether input on `screen` counts: not while the area (`region`, or a drag) is on
    /// another screen.
    fn takes(&self, screen: usize, region: Option<(usize, PxRect)>) -> bool {
        self.active_screen(region).is_none_or(|a| a == screen)
    }

    /// A press on `screen`; `region` is the area already chosen, if any.
    pub fn press(&mut self, screen: usize, p: PxPoint, region: Option<(usize, PxRect)>) {
        if !self.takes(screen, region) {
            return;
        }
        let window = self.select_mut(screen).and_then(|s| {
            // Without a drag this only moves the pointer, so the hovered window is current.
            s.motion(p);
            s.hovered_window().map(|w| w.rect)
        });
        self.press_window = window;
        if let Some(s) = self.select_mut(screen) {
            s.press(p);
        }
    }

    /// The pointer moved on `screen`; `region` as for [`Self::press`].
    pub fn motion(&mut self, screen: usize, p: PxPoint, region: Option<(usize, PxRect)>) {
        if !self.takes(screen, region) {
            return;
        }
        if let Some(s) = self.select_mut(screen) {
            s.motion(p);
        }
    }

    /// The pointer was released: the area dragged, if a drag on `screen` ended.
    pub fn release(&mut self, screen: usize, p: PxPoint) -> Option<Dragged> {
        let scale = self.scales.get(screen).copied().unwrap_or(1.0);
        let window = self.press_window;
        let s = self.select_mut(screen)?;
        if !s.is_dragging() {
            return None;
        }
        s.release(p);
        let rect = s.selection().filter(|_| s.phase() == Phase::Edit)?;
        Some(Dragged {
            rect,
            window,
            bounds: s.bounds(),
            scale,
        })
    }

    /// Forget any area: choose again.
    pub fn reset(&mut self) {
        for s in self.selects.iter_mut().flatten() {
            s.reset();
        }
    }
}
