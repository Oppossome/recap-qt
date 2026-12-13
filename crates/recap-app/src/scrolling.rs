//! The scrolling capture overlay's state (FEATURES › 09): choosing an area on the live
//! screens, then capturing while the user (or Auto-scroll) scrolls the page under it. Pure
//! logic; the `Overlay` bridge runs the screencast and the stitcher thread
//! ([`crate::scroll_worker`]) and moves this along.
//!
//! ```text
//! Starting ──cast ready──▶ Select ──area──▶ Capturing ──Done / Copy / Save / Ctrl+E──▶ Finishing ──▶ (idle)
//!    │  └── from the capture tool (Ctrl+L): ──────▲  │
//!    │      the region comes along                 │  └──Esc──▶ Select ──Esc──▶ (Capture menu, frozen again)
//!    ▼ denied
//!  (menu)
//! ```

use std::sync::Arc;
use std::time::{Duration, Instant};

use recap_core::selection::SnapWindow;
use recap_core::{Frame, PxPoint, PxRect, PxSize};
use recap_stitch::{Position, Status};

use crate::live_select::LiveSelect;

/// A drag smaller than this (logical px, either side) means the window under the pointer.
/// FEATURES › 09: the area must reach 40 px into the part that scrolls.
pub const MIN_SIZE: f64 = 40.0;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ScrollPhase {
    /// Asking for the screens (the portal may show its dialog).
    Starting,
    Select,
    Capturing,
    /// The image is being put together and handed on.
    Finishing,
}

impl ScrollPhase {
    pub fn id(self) -> &'static str {
        match self {
            ScrollPhase::Starting => "starting",
            ScrollPhase::Select => "select",
            ScrollPhase::Capturing => "capturing",
            ScrollPhase::Finishing => "finishing",
        }
    }
}

/// What a release in Select did.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Released {
    /// No drag ended here.
    Nothing,
    /// An area was chosen: capturing starts.
    Chosen,
    /// A click, or a tiny drag, with no window under it.
    NoWindow,
}

#[derive(Debug, Clone)]
pub struct ScrollSession {
    pub phase: ScrollPhase,
    live: LiveSelect,
    /// The area being captured: screen and rectangle in its device pixels.
    pub region: Option<(usize, PxRect)>,
    /// From the capture tool: the region on the frozen screen, placed on the cast once it
    /// runs.
    carried: Option<(usize, PxRect)>,
    /// The stitcher's last word, while capturing.
    pub status: Option<Status>,
    /// The live preview (FEATURES › 09 › Live preview).
    pub preview: Option<Arc<Frame>>,
    /// Auto-scroll is running.
    pub auto: bool,
    /// The cast can turn the wheel.
    pub can_auto: bool,
    /// Auto-scroll reached the end of the page.
    pub ended: bool,
}

impl Default for ScrollSession {
    fn default() -> Self {
        Self::new()
    }
}

impl ScrollSession {
    pub fn new() -> Self {
        Self {
            phase: ScrollPhase::Starting,
            live: LiveSelect::default(),
            region: None,
            carried: None,
            status: None,
            preview: None,
            auto: false,
            can_auto: false,
            ended: false,
        }
    }

    /// From the capture tool: `rect` of frozen screen `screen` is the area.
    pub fn carrying(screen: usize, rect: PxRect) -> Self {
        Self {
            carried: Some((screen, rect)),
            ..Self::new()
        }
    }

    /// The screens are shared (see [`LiveSelect::new`]). `cast_per_frozen[i]` is how many
    /// cast pixels make one frozen pixel on screen `i`, to place a carried region. With one,
    /// capturing starts at once.
    pub fn cast_ready(
        &mut self,
        sizes: &[Option<PxSize>],
        scales: &[f64],
        windows: Vec<Vec<SnapWindow>>,
        cast_per_frozen: &[f64],
        can_auto: bool,
    ) {
        self.live = LiveSelect::new(sizes, scales, windows);
        self.can_auto = can_auto;
        self.phase = ScrollPhase::Select;
        if let Some((screen, r)) = self.carried.take() {
            let k = cast_per_frozen.get(screen).copied().unwrap_or(1.0);
            let scaled = r.scaled(k);
            if let Some(rect) = self.live.bounds(screen).and_then(|b| scaled.intersect(&b)) {
                self.capture(screen, rect);
            }
        }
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
        if self.phase != ScrollPhase::Select || self.active_screen().is_some_and(|a| a != screen) {
            return;
        }
        self.live.press(screen, p);
    }

    pub fn motion(&mut self, screen: usize, p: PxPoint) {
        if self.phase != ScrollPhase::Select || self.active_screen().is_some_and(|a| a != screen) {
            return;
        }
        self.live.motion(screen, p);
    }

    pub fn release(&mut self, screen: usize, p: PxPoint) -> Released {
        if self.phase != ScrollPhase::Select {
            return Released::Nothing;
        }
        let Some(d) = self.live.release(screen, p) else {
            return Released::Nothing;
        };
        // A click (or a drag too small to be meant) takes the window under the pointer. A
        // click on the bare desktop selects the whole screen: that is not something that
        // scrolls.
        let rect = match (d.is_small(MIN_SIZE, MIN_SIZE), d.window) {
            (true, Some(w)) => w,
            (false, _) if d.window.is_some() || d.rect != d.bounds => d.rect,
            _ => {
                self.live.reset();
                return Released::NoWindow;
            }
        };
        match rect.intersect(&d.bounds) {
            Some(r) => {
                self.capture(screen, r);
                Released::Chosen
            }
            None => {
                self.live.reset();
                Released::NoWindow
            }
        }
    }

    fn capture(&mut self, screen: usize, rect: PxRect) {
        self.region = Some((screen, rect));
        self.phase = ScrollPhase::Capturing;
        self.status = None;
        self.preview = None;
        self.auto = false;
        self.ended = false;
    }

    /// Back to choosing an area (Esc while capturing, Cancel).
    pub fn reselect(&mut self) {
        self.region = None;
        self.status = None;
        self.preview = None;
        self.auto = false;
        self.ended = false;
        self.live.reset();
        self.phase = ScrollPhase::Select;
    }
}

/// When Auto-scroll turns the wheel, and when it stops (FEATURES › 09, architecture §04 ›
/// Scrolling capture). One notch at a time, the next only once the page has been seen to
/// move, so it never outruns the frames. It ends when a notch moves nothing for
/// [`END_AFTER`], and stops when the page moves up, which only the user can have done.
#[derive(Debug, Clone, Default)]
pub struct AutoPace {
    on: bool,
    stepped_at: Option<Instant>,
    moved_since_step: bool,
    last: Option<Position>,
}

/// Least time between two notches.
pub const STEP_EVERY: Duration = Duration::from_millis(110);
/// A notch that moved nothing for this long: the end of the page.
pub const END_AFTER: Duration = Duration::from_millis(500);

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Pace {
    /// Turn the wheel one notch now.
    Step,
    Wait,
    /// The page stopped moving: the end.
    Ended,
    /// The page moved up: the user took over.
    Interrupted,
}

impl AutoPace {
    #[cfg(test)]
    pub fn is_on(&self) -> bool {
        self.on
    }

    /// Start or stop. `at` is where the page is now.
    pub fn set(&mut self, on: bool, at: Option<Position>) {
        *self = AutoPace {
            on,
            last: at,
            ..AutoPace::default()
        };
    }

    /// The stitcher placed a frame at `at`; what to do at `now`.
    pub fn tick(&mut self, at: Option<Position>, now: Instant) -> Pace {
        if !self.on {
            self.last = at;
            return Pace::Wait;
        }
        if let (Some(before), Some(at)) = (self.last, at)
            && before != at
        {
            if before.segment == at.segment && at.offset < before.offset {
                self.on = false;
                return Pace::Interrupted;
            }
            self.moved_since_step = true;
        }
        if at.is_some() {
            self.last = at;
        }
        let Some(stepped) = self.stepped_at else {
            return self.step(now);
        };
        let since = now.saturating_duration_since(stepped);
        if self.moved_since_step && since >= STEP_EVERY {
            self.step(now)
        } else if !self.moved_since_step && since >= END_AFTER {
            self.on = false;
            Pace::Ended
        } else {
            Pace::Wait
        }
    }

    fn step(&mut self, now: Instant) -> Pace {
        self.stepped_at = Some(now);
        self.moved_since_step = false;
        Pace::Step
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn ready(carried: Option<(usize, PxRect)>) -> ScrollSession {
        let mut s = match carried {
            Some((screen, r)) => ScrollSession::carrying(screen, r),
            None => ScrollSession::new(),
        };
        let window = SnapWindow {
            rect: PxRect::new(100, 100, 300, 200),
            title: "Browser".into(),
        };
        s.cast_ready(
            &[Some(PxSize::new(1920, 1080)), None],
            &[1.0, 1.0],
            vec![vec![window], vec![]],
            &[2.0, 1.0],
            true,
        );
        s
    }

    fn drag(s: &mut ScrollSession, a: (i32, i32), b: (i32, i32)) -> Released {
        s.press(0, PxPoint::new(a.0, a.1));
        s.motion(0, PxPoint::new(b.0, b.1));
        s.release(0, PxPoint::new(b.0, b.1))
    }

    #[test]
    fn a_drag_is_captured_as_drawn() {
        let mut s = ready(None);
        assert_eq!(s.phase, ScrollPhase::Select);
        assert_eq!(drag(&mut s, (10, 10), (211, 161)), Released::Chosen);
        assert_eq!(s.region, Some((0, PxRect::new(10, 10, 201, 151))));
        assert_eq!(s.phase, ScrollPhase::Capturing);
        assert!(s.can_auto);
    }

    #[test]
    fn a_click_takes_the_window_and_nowhere_is_refused() {
        let mut s = ready(None);
        s.motion(0, PxPoint::new(150, 150));
        assert_eq!(drag(&mut s, (150, 150), (160, 160)), Released::Chosen);
        assert_eq!(s.region, Some((0, PxRect::new(100, 100, 300, 200))));
        s.reselect();
        // Outside any window: not the screen, unlike recording.
        s.motion(0, PxPoint::new(1000, 900));
        assert_eq!(drag(&mut s, (1000, 900), (1010, 905)), Released::NoWindow);
        assert_eq!(s.phase, ScrollPhase::Select);
        assert!(s.region.is_none() && s.active_screen().is_none());
    }

    #[test]
    fn a_carried_region_skips_select_at_cast_scale() {
        // The cast has twice the frozen resolution here.
        let s = ready(Some((0, PxRect::new(10, 20, 100, 50))));
        assert_eq!(s.phase, ScrollPhase::Capturing);
        assert_eq!(s.region, Some((0, PxRect::new(20, 40, 200, 100))));
        // On a screen that is not shared: choose again.
        let s = ready(Some((1, PxRect::new(10, 20, 100, 50))));
        assert_eq!(s.phase, ScrollPhase::Select);
        assert!(s.region.is_none());
    }

    #[test]
    fn reselect_clears_the_capture() {
        let mut s = ready(None);
        drag(&mut s, (10, 10), (300, 300));
        s.auto = true;
        s.reselect();
        assert_eq!(s.phase, ScrollPhase::Select);
        assert!(s.region.is_none() && !s.auto && s.status.is_none());
        // Nothing moves outside Select.
        s.phase = ScrollPhase::Finishing;
        assert_eq!(drag(&mut s, (10, 10), (300, 300)), Released::Nothing);
    }

    fn at(offset: i64) -> Option<Position> {
        Some(Position { segment: 0, offset })
    }

    #[test]
    fn auto_scroll_waits_for_the_page_to_move() {
        let t0 = Instant::now();
        let ms = |n| t0 + Duration::from_millis(n);
        let mut p = AutoPace::default();
        assert_eq!(p.tick(at(0), ms(0)), Pace::Wait, "off");
        p.set(true, at(0));
        assert_eq!(p.tick(at(0), ms(0)), Pace::Step);
        assert_eq!(p.tick(at(0), ms(200)), Pace::Wait, "not moved yet");
        assert_eq!(p.tick(at(40), ms(230)), Pace::Step, "moved: the next notch");
        assert_eq!(p.tick(at(80), ms(260)), Pace::Wait, "not before STEP_EVERY");
        assert_eq!(p.tick(at(80), ms(400)), Pace::Step);
        assert_eq!(p.tick(at(80), ms(700)), Pace::Wait);
        assert_eq!(
            p.tick(at(80), ms(901)),
            Pace::Ended,
            "a notch moved nothing"
        );
        assert!(!p.is_on());
    }

    #[test]
    fn scrolling_up_by_hand_stops_auto_scroll() {
        let t0 = Instant::now();
        let mut p = AutoPace::default();
        p.set(true, at(100));
        assert_eq!(p.tick(at(100), t0), Pace::Step);
        assert_eq!(p.tick(at(60), t0), Pace::Interrupted);
        assert!(!p.is_on());
        // A jump to another part (a gap) is still progress.
        p.set(true, at(100));
        p.tick(at(100), t0);
        let gap = Some(Position {
            segment: 1,
            offset: 0,
        });
        assert_eq!(p.tick(gap, t0 + STEP_EVERY), Pace::Step);
    }
}
