//! The recording overlay's state (FEATURES › 04): choosing an area on the live screens,
//! the countdown, recording and pausing. Pure logic; the `Overlay` bridge runs the
//! screencast and the recorder and moves this along.
//!
//! ```text
//! Starting ──cast ready──▶ Select ──area──▶ Countdown ──3 s / click / Space──▶ Live ⇄ Paused
//!     │ denied               ▲ Esc ◀──────────┘                                │
//!     ▼                      └──────────── Discard (Esc) ◀──────────────────────┤
//!   (menu)                                                         Stop ──▶ Saving ──▶ (idle)
//! ```

use recap_core::selection::SnapWindow;
use recap_core::{PxPoint, PxRect, PxSize};

use crate::live_select::LiveSelect;

/// A drag smaller than this (logical px) falls back to the window under the pointer or the
/// whole screen.
pub const MIN_WIDTH: f64 = 40.0;
pub const MIN_HEIGHT: f64 = 30.0;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum RecPhase {
    /// Asking for the screens (the portal may show its dialog).
    Starting,
    Select,
    Countdown,
    Live,
    Paused,
    /// Stopped; the file is being finished.
    Saving,
}

impl RecPhase {
    pub fn id(self) -> &'static str {
        match self {
            RecPhase::Starting => "starting",
            RecPhase::Select => "select",
            RecPhase::Countdown => "countdown",
            RecPhase::Live => "live",
            RecPhase::Paused => "paused",
            RecPhase::Saving => "saving",
        }
    }

    /// Recording (or paused): the encoder is running.
    pub fn is_recording(self) -> bool {
        matches!(self, RecPhase::Live | RecPhase::Paused)
    }
}

#[derive(Debug, Clone)]
pub struct RecordSession {
    pub phase: RecPhase,
    live: LiveSelect,
    /// The chosen area: screen and rectangle in its device pixels (even sizes).
    pub region: Option<(usize, PxRect)>,
}

impl Default for RecordSession {
    fn default() -> Self {
        Self::new()
    }
}

impl RecordSession {
    pub fn new() -> Self {
        Self {
            phase: RecPhase::Starting,
            live: LiveSelect::default(),
            region: None,
        }
    }

    /// The screens are shared. `sizes[i]` is the frame size of screen `i` (`None`: not
    /// shared), `scales[i]` its device pixels per logical pixel, `windows[i]` the windows
    /// on it in its device pixels.
    pub fn cast_ready(
        &mut self,
        sizes: &[Option<PxSize>],
        scales: &[f64],
        windows: Vec<Vec<SnapWindow>>,
    ) {
        self.live = LiveSelect::new(sizes, scales, windows);
        self.region = None;
        self.phase = RecPhase::Select;
    }

    /// The live-screen selection.
    pub fn live(&self) -> &LiveSelect {
        &self.live
    }

    /// The screen with the area (chosen, or being dragged).
    pub fn active_screen(&self) -> Option<usize> {
        self.live.active_screen(self.region)
    }

    pub fn press(&mut self, screen: usize, p: PxPoint) {
        if self.phase != RecPhase::Select {
            return;
        }
        if self.active_screen().is_some_and(|a| a != screen) {
            return;
        }
        self.live.press(screen, p);
    }

    pub fn motion(&mut self, screen: usize, p: PxPoint) {
        if self.phase != RecPhase::Select {
            return;
        }
        match self.active_screen() {
            Some(a) if a != screen => {}
            _ => self.live.motion(screen, p),
        }
    }

    /// The pointer was released. True when an area was chosen (the countdown starts).
    pub fn release(&mut self, screen: usize, p: PxPoint) -> bool {
        if self.phase != RecPhase::Select {
            return false;
        }
        let Some(d) = self.live.release(screen, p) else {
            return false;
        };
        // Too small to be meant: the window that was under the pointer, or the screen.
        let rect = if d.is_small(MIN_WIDTH, MIN_HEIGHT) {
            d.window.unwrap_or(d.bounds)
        } else {
            d.rect
        };
        self.choose(screen, rect)
    }

    /// `Space`: the whole screen under the pointer.
    pub fn select_full(&mut self, screen: usize) -> bool {
        if self.phase != RecPhase::Select {
            return false;
        }
        let Some(bounds) = self.live.bounds(screen) else {
            return false;
        };
        self.choose(screen, bounds)
    }

    fn choose(&mut self, screen: usize, rect: PxRect) -> bool {
        // The encoder needs even sizes.
        let mut r = rect.round_even();
        r.width = r.width.max(2);
        r.height = r.height.max(2);
        self.region = Some((screen, r));
        self.phase = RecPhase::Countdown;
        true
    }

    /// Back to choosing an area (Esc in the countdown, Discard).
    pub fn reselect(&mut self) {
        self.region = None;
        self.live.reset();
        self.phase = RecPhase::Select;
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ready() -> RecordSession {
        let mut r = RecordSession::new();
        let window = SnapWindow {
            rect: PxRect::new(100, 100, 300, 200),
            title: "Editor".into(),
        };
        r.cast_ready(
            &[Some(PxSize::new(1920, 1080)), None],
            &[1.0, 1.0],
            vec![vec![window], vec![]],
        );
        r
    }

    fn drag(r: &mut RecordSession, s: usize, a: (i32, i32), b: (i32, i32)) -> bool {
        r.press(s, PxPoint::new(a.0, a.1));
        r.motion(s, PxPoint::new(b.0, b.1));
        r.release(s, PxPoint::new(b.0, b.1))
    }

    #[test]
    fn a_drag_chooses_an_even_area() {
        let mut r = ready();
        assert_eq!(r.phase, RecPhase::Select);
        assert!(drag(&mut r, 0, (10, 10), (211, 161)));
        assert_eq!(r.region, Some((0, PxRect::new(10, 10, 200, 150))));
        assert_eq!(r.phase, RecPhase::Countdown);
    }

    #[test]
    fn small_drags_fall_back_to_window_or_screen() {
        let mut r = ready();
        // Inside the window, 20 px wide: the window.
        r.motion(0, PxPoint::new(150, 150));
        assert!(drag(&mut r, 0, (150, 150), (170, 200)));
        assert_eq!(r.region, Some((0, PxRect::new(100, 100, 300, 200))));
        r.reselect();
        // Outside any window: the whole screen.
        r.motion(0, PxPoint::new(1000, 900));
        assert!(drag(&mut r, 0, (1000, 900), (1030, 920)));
        assert_eq!(r.region, Some((0, PxRect::new(0, 0, 1920, 1080))));
    }

    #[test]
    fn unshared_screens_cannot_be_chosen() {
        let mut r = ready();
        assert!(!drag(&mut r, 1, (10, 10), (200, 200)));
        assert!(!r.select_full(1));
        assert!(r.region.is_none());
        assert!(r.live().is_shared(0) && !r.live().is_shared(1));
    }

    #[test]
    fn space_takes_the_screen_and_reselect_resets() {
        let mut r = ready();
        assert!(r.select_full(0));
        assert_eq!(r.region.unwrap().1, PxRect::new(0, 0, 1920, 1080));
        r.reselect();
        assert_eq!(r.phase, RecPhase::Select);
        assert!(r.region.is_none() && r.active_screen().is_none());
    }

    #[test]
    fn nothing_moves_outside_select() {
        let mut r = ready();
        r.phase = RecPhase::Live;
        assert!(!drag(&mut r, 0, (10, 10), (300, 300)));
        assert!(!r.select_full(0));
    }
}
