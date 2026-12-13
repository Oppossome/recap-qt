//! [`AppController`]: the overlay state machine (architecture §05). It owns the
//! [`FrozenDesktop`] while an overlay is up, the region selection of each screen and the
//! annotations on the chosen region.
//!
//! Pure Rust and GUI-thread only. The `Overlay` bridge drives it and shows its state; the
//! `FrozenScreen` and `AnnotationCanvas` items read from it through [`with`].
//!
//! ```text
//! Idle ──start──▶ Freezing ──frozen──▶ Menu ──1──▶ Screenshot ──Copy/Save──▶ Idle
//!                     │                 │  ◀──Esc──    │
//!                     └──failed──▶ Idle └──Esc──▶ Idle  (Esc in edit phase: deselect the
//!                                                        annotation, then back to select)
//! ```

use std::cell::RefCell;
use std::path::PathBuf;
use std::sync::Arc;
use std::time::SystemTime;

use recap_annotate::{
    Annotator, ApproxMeasure, DisplayList, DrawOptions, Pt, RectF, Style, TextMeasure, Tool,
};
use recap_capture::WindowInfo;
use recap_core::quick_access::{Card, CardId, QuickAccessList};
use recap_core::selection::{CursorHint, Phase, RegionSelect, SnapWindow};
use recap_core::{Capture, Frame, FrozenDesktop, PxPoint, PxRect, PxSize};
use recap_ocr::OcrResult;

use crate::command::Mode;
use crate::live_select::LiveSelect;
use crate::recording::{RecPhase, RecordSession};
use crate::scrolling::{ScrollPhase, ScrollSession};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OverlayState {
    Idle,
    Freezing,
    Menu,
    Screenshot,
    /// Grab text, in place over the frozen screens.
    Ocr,
    /// Pick colour, in place over the frozen screens.
    Colour,
    /// Recording over the live screens (see [`RecordSession`] for its phases).
    Record,
    /// Scrolling capture over the live screens (see [`ScrollSession`]).
    Scroll,
}

impl OverlayState {
    pub fn id(self) -> &'static str {
        match self {
            OverlayState::Idle => "idle",
            OverlayState::Freezing => "freezing",
            OverlayState::Menu => "menu",
            OverlayState::Screenshot => "screenshot",
            OverlayState::Ocr => "ocr",
            OverlayState::Colour => "colour",
            OverlayState::Record => "record",
            OverlayState::Scroll => "scroll",
        }
    }
}

/// Grab text: the region being read (FEATURES › 01 › Grab text), in local device pixels of
/// `screen`.
#[derive(Debug, Clone, Default)]
pub struct OcrSelect {
    pub screen: usize,
    start: Option<PxPoint>,
    pub rect: Option<PxRect>,
    /// Bumped per region, so a late result for an abandoned one is ignored.
    pub job: u32,
    /// Tesseract is reading `rect`.
    pub busy: bool,
    pub result: Option<OcrResult>,
}

impl OcrSelect {
    pub fn is_dragging(&self) -> bool {
        self.start.is_some()
    }
}

/// Regions smaller than this (logical px, either side) are ignored.
pub const OCR_MIN: f64 = 8.0;
/// What `Esc` did.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum EscapeOutcome {
    /// Typing was cancelled or the selected annotation deselected.
    Annotation,
    /// A selection went back to region select.
    ReselectRegion,
    /// The capture tool closed; the menu is back.
    BackToMenu,
    /// The overlay closed; screens are unfrozen.
    Cancelled,
    /// Recording: the recording is thrown away and the area chosen again.
    Discard,
    /// Scrolling capture: area selection was left; freeze the screens again for the
    /// Capture menu.
    Refreeze,
    Ignored,
}

/// What the overlay is doing, holding what only that mode has: whatever a mode leaves
/// behind goes with it.
// One lives for the whole process, so the size gap between variants costs nothing.
#[allow(clippy::large_enum_variant)]
enum Session {
    Idle,
    Freezing,
    Menu,
    /// The annotations on the chosen region; `None` until a region is chosen.
    Screenshot(Option<Annotator>),
    Ocr(OcrSelect),
    Colour,
    Record(RecordSession),
    Scroll(ScrollSession),
}

impl Session {
    fn state(&self) -> OverlayState {
        match self {
            Session::Idle => OverlayState::Idle,
            Session::Freezing => OverlayState::Freezing,
            Session::Menu => OverlayState::Menu,
            Session::Screenshot(_) => OverlayState::Screenshot,
            Session::Ocr(_) => OverlayState::Ocr,
            Session::Colour => OverlayState::Colour,
            Session::Record(_) => OverlayState::Record,
            Session::Scroll(_) => OverlayState::Scroll,
        }
    }
}

pub struct AppController {
    session: Session,
    desktop: Option<Arc<FrozenDesktop>>,
    /// One per screen of `desktop`, same order.
    selects: Vec<RegionSelect>,
    /// Bumped whenever `desktop` changes, so views know to reload.
    generation: u32,
    menu_screen: usize,
    pointer_screen: Option<usize>,
    can_snap: bool,
    /// Tool, colour and stroke for the next annotator; follows the current one.
    style: Style,
    /// Bumped whenever anything the annotation canvas draws may have changed.
    annotation_rev: u32,
    measure: fn() -> Box<dyn TextMeasure>,
    quick: QuickAccessList,
    quick_screen: usize,
    quick_toast: Option<crate::captures::Toast>,
    /// The last Grab text job handed out. Kept across sessions, so a result that arrives
    /// after its session ended never matches a later one.
    ocr_job: u32,
    /// Windows reported at the last freeze, global device px (snapping while recording).
    windows: Vec<WindowInfo>,
}

impl Default for AppController {
    fn default() -> Self {
        Self {
            session: Session::Idle,
            desktop: None,
            selects: Vec::new(),
            generation: 0,
            menu_screen: 0,
            pointer_screen: None,
            can_snap: false,
            style: Style::default(),
            annotation_rev: 0,
            measure: || Box::new(ApproxMeasure),
            quick: QuickAccessList::default(),
            quick_screen: 0,
            quick_toast: None,
            ocr_job: 0,
            windows: Vec::new(),
        }
    }
}

impl AppController {
    pub fn state(&self) -> OverlayState {
        self.session.state()
    }

    /// Move to `next`. Leaving a screenshot keeps its style for the next one.
    fn set_session(&mut self, next: Session) {
        if let Session::Screenshot(Some(a)) = std::mem::replace(&mut self.session, next) {
            self.style = a.style();
            self.bump_annotations();
        }
    }

    /// A fresh Grab text session, with a job id no earlier one had.
    fn new_ocr(&mut self) -> OcrSelect {
        self.ocr_job = self.ocr_job.wrapping_add(1);
        OcrSelect {
            job: self.ocr_job,
            ..OcrSelect::default()
        }
    }
    pub fn generation(&self) -> u32 {
        self.generation
    }
    pub fn desktop(&self) -> Option<&Arc<FrozenDesktop>> {
        self.desktop.as_ref()
    }
    pub fn menu_screen(&self) -> usize {
        self.menu_screen
    }
    pub fn pointer_screen(&self) -> Option<usize> {
        self.pointer_screen
    }
    /// Whether clicks can snap to windows (the backend listed some).
    pub fn can_snap(&self) -> bool {
        self.can_snap
    }
    pub fn select(&self, screen: usize) -> Option<&RegionSelect> {
        self.selects.get(screen)
    }

    /// The screen whose selection is chosen or being dragged.
    pub fn active_screen(&self) -> Option<usize> {
        self.selects
            .iter()
            .position(|s| s.phase() == Phase::Edit || s.is_dragging())
    }

    /// Where toasts and keyboard focus belong right now.
    pub fn focus_screen(&self) -> usize {
        match &self.session {
            Session::Screenshot(_) => self
                .active_screen()
                .or(self.pointer_screen)
                .unwrap_or(self.menu_screen),
            Session::Ocr(ocr) if ocr.rect.is_some() => ocr.screen,
            Session::Record(_) | Session::Scroll(_) => self
                .live_active_screen()
                .or(self.pointer_screen)
                .unwrap_or(self.menu_screen),
            Session::Ocr(_) | Session::Colour => self.pointer_screen.unwrap_or(self.menu_screen),
            Session::Idle | Session::Freezing | Session::Menu => self.menu_screen,
        }
    }

    /// Device pixels per logical pixel of `screen`.
    pub fn scale(&self, screen: usize) -> f64 {
        self.desktop
            .as_ref()
            .and_then(|d| d.screens.get(screen))
            .map_or(1.0, |s| s.output.scale.0)
    }

    /// A trigger arrived. Returns false if an overlay is already up (only one at a time).
    pub fn begin_freeze(&mut self) -> bool {
        if !matches!(self.session, Session::Idle) {
            return false;
        }
        self.set_session(Session::Freezing);
        true
    }

    /// The screens are frozen: show the Capture menu on `menu_screen`.
    pub fn frozen(&mut self, desktop: FrozenDesktop, windows: &[WindowInfo], menu_screen: usize) {
        self.selects = desktop
            .screens
            .iter()
            .map(|s| {
                let g = s.output.geometry;
                let local = windows
                    .iter()
                    .map(|w| SnapWindow {
                        rect: w.rect.translated(-g.x, -g.y),
                        title: w.title.clone(),
                    })
                    .collect();
                let bounds = PxRect::new(0, 0, s.frame.width(), s.frame.height());
                RegionSelect::new(bounds, s.output.scale.0, local)
            })
            .collect();
        self.can_snap = !windows.is_empty();
        self.windows = windows.to_vec();
        self.menu_screen = menu_screen.min(desktop.screens.len().saturating_sub(1));
        self.desktop = Some(Arc::new(desktop));
        self.generation = self.generation.wrapping_add(1);
        self.pointer_screen = None;
        self.set_session(Session::Menu);
    }

    pub fn freeze_failed(&mut self) {
        self.close();
    }

    /// Leave the overlay and drop the frozen frames.
    pub fn close(&mut self) {
        self.set_session(Session::Idle);
        self.desktop = None;
        self.selects.clear();
        self.generation = self.generation.wrapping_add(1);
        self.pointer_screen = None;
    }

    /// A mode card was chosen. Returns false when the Capture menu is not showing.
    pub fn choose_mode(&mut self, mode: Mode) -> bool {
        if !matches!(self.session, Session::Menu) {
            return false;
        }
        let next = match mode {
            Mode::Screenshot => {
                self.selects.iter_mut().for_each(RegionSelect::reset);
                Session::Screenshot(None)
            }
            Mode::Ocr => Session::Ocr(self.new_ocr()),
            Mode::Colour => Session::Colour,
            Mode::Record => Session::Record(RecordSession::new()),
            Mode::Scroll => Session::Scroll(ScrollSession::new()),
        };
        self.set_session(next);
        true
    }

    pub fn escape(&mut self) -> EscapeOutcome {
        match &mut self.session {
            Session::Menu => {
                self.close();
                EscapeOutcome::Cancelled
            }
            Session::Screenshot(annotator) => {
                if let Some(a) = annotator
                    && (a.cancel_text() || a.deselect())
                {
                    self.bump_annotations();
                    EscapeOutcome::Annotation
                } else if let Some(i) = self.active_screen() {
                    self.selects[i].reset();
                    self.set_session(Session::Screenshot(None));
                    EscapeOutcome::ReselectRegion
                } else {
                    self.set_session(Session::Menu);
                    EscapeOutcome::BackToMenu
                }
            }
            Session::Ocr(_) | Session::Colour => {
                self.set_session(Session::Menu);
                EscapeOutcome::BackToMenu
            }
            Session::Record(record) => match record.phase {
                RecPhase::Starting | RecPhase::Select => {
                    self.close();
                    EscapeOutcome::Cancelled
                }
                RecPhase::Countdown => {
                    record.reselect();
                    EscapeOutcome::ReselectRegion
                }
                RecPhase::Live | RecPhase::Paused => {
                    record.reselect();
                    EscapeOutcome::Discard
                }
                RecPhase::Saving => EscapeOutcome::Ignored,
            },
            Session::Scroll(scroll) => match scroll.phase {
                ScrollPhase::Starting => {
                    self.close();
                    EscapeOutcome::Cancelled
                }
                // Back to the Capture menu, on screens frozen again (FEATURES › 09).
                ScrollPhase::Select => {
                    self.close();
                    EscapeOutcome::Refreeze
                }
                ScrollPhase::Capturing => {
                    scroll.reselect();
                    EscapeOutcome::ReselectRegion
                }
                ScrollPhase::Finishing => EscapeOutcome::Ignored,
            },
            Session::Idle | Session::Freezing => EscapeOutcome::Ignored,
        }
    }

    /// The pointer entered `screen`. The menu follows it while it is open.
    pub fn pointer_entered(&mut self, screen: usize) {
        if screen >= self.selects.len() {
            return;
        }
        self.pointer_screen = Some(screen);
        if matches!(self.session, Session::Menu) {
            self.menu_screen = screen;
        }
    }

    /// Pointer motion on `screen`, with `shift` held or not (it constrains shapes).
    pub fn pointer_moved(&mut self, screen: usize, p: PxPoint, shift: bool) {
        self.pointer_entered(screen);
        if self.state() != OverlayState::Screenshot {
            return;
        }
        match self.active_screen() {
            // While one screen has the selection, others only track the pointer.
            Some(a) if a != screen => {}
            _ => {
                let Some(s) = self.selects.get_mut(screen) else {
                    return;
                };
                let region_drag = s.is_dragging() && s.phase() == Phase::Edit;
                // Without a drag this only tracks the pointer (handles, cursor).
                s.motion(p);
                if region_drag {
                    self.bump_annotations();
                } else if let Some(a) = self.annotator_mut()
                    && a.is_dragging()
                {
                    a.motion(Pt::from(p), shift);
                    self.bump_annotations();
                }
            }
        }
    }

    pub fn pointer_pressed(&mut self, screen: usize, p: PxPoint) {
        if self.state() != OverlayState::Screenshot || screen >= self.selects.len() {
            return;
        }
        match self.active_screen() {
            // Selections across monitors are not supported (§10): a press on another
            // screen is ignored while one has a region.
            Some(a) if a != screen => {}
            Some(_) if self.selects[screen].phase() == Phase::Edit => self.edit_press(screen, p),
            _ => self.selects[screen].press(p),
        }
    }

    /// A press on the chosen region: handles resize it; with Select, empty space inside
    /// moves it; everything else inside goes to the annotations.
    fn edit_press(&mut self, screen: usize, p: PxPoint) {
        let s = &mut self.selects[screen];
        let Some(sel) = s.selection() else { return };
        let Session::Screenshot(Some(a)) = &mut self.session else {
            s.press(p);
            return;
        };
        let pt = Pt::from(p);
        if a.text_draft().is_some() {
            // Clicking anywhere finishes the text being typed.
            a.press(pt);
        } else if a.handle_at(pt).is_some() {
            // The selected shape's handles win over the region's.
            a.press(pt);
        } else if s.handle_at(p).is_some() {
            s.press(p);
        } else if sel.contains(p) {
            if a.tool() == Tool::Select && a.hit(pt).is_none() {
                a.deselect();
                s.press(p);
            } else {
                a.press(pt);
            }
        }
        self.bump_annotations();
    }

    pub fn pointer_released(&mut self, screen: usize, p: PxPoint) {
        if self.state() != OverlayState::Screenshot {
            return;
        }
        if let Some(s) = self.selects.get_mut(screen)
            && s.is_dragging()
        {
            s.release(p);
            self.ensure_annotator();
            self.bump_annotations();
        } else if let Some(a) = self.annotator_mut()
            && a.is_dragging()
        {
            a.release_at(Pt::from(p));
            self.bump_annotations();
        }
    }

    /// `Space` on `screen`: select all of it.
    pub fn select_full(&mut self, screen: usize) {
        if self.state() != OverlayState::Screenshot || self.active_screen().is_some() {
            return;
        }
        if let Some(s) = self.selects.get_mut(screen) {
            s.select_full();
            self.ensure_annotator();
        }
    }

    pub fn cursor(&self, screen: usize) -> CursorHint {
        let Some(s) = self.selects.get(screen) else {
            return CursorHint::Arrow;
        };
        let (Some(a), Some(p), Some(sel)) = (self.annotator(), s.pointer(), s.selection()) else {
            return s.cursor();
        };
        if s.phase() != Phase::Edit || self.active_screen() != Some(screen) {
            return s.cursor();
        }
        let pt = Pt::from(p);
        if a.is_dragging() {
            return a.select_cursor(pt).unwrap_or(CursorHint::Crosshair);
        }
        if !s.is_dragging()
            && let Some(h) = a.handle_at(pt)
        {
            return h.cursor();
        }
        if s.is_dragging() || s.handle_at(p).is_some() || !sel.contains(p) {
            return s.cursor();
        }
        match a.tool() {
            Tool::Select => a.select_cursor(pt).unwrap_or(CursorHint::Grab),
            Tool::Text => CursorHint::Text,
            _ => CursorHint::Crosshair,
        }
    }

    /// The chosen region in local device pixels, once it is chosen.
    pub fn chosen(&self) -> Option<(usize, PxRect)> {
        let i = self.active_screen()?;
        let s = &self.selects[i];
        (s.phase() == Phase::Edit).then_some((i, s.selection()?))
    }

    /// The chosen region cut from the frozen screen, without annotations.
    pub fn selected_frame(&self) -> Option<Frame> {
        let (i, sel) = self.chosen()?;
        self.desktop.as_ref()?.screens.get(i)?.frame.crop(sel)
    }

    /// What to export: the region cut from the frozen screen, where it was, and the
    /// annotations to draw over it (clean: no selection outline). Text still being typed is
    /// committed first.
    pub fn flatten(&mut self) -> Option<(Frame, PxRect, DisplayList)> {
        if let Some(a) = self.annotator_mut()
            && a.commit_text()
        {
            self.bump_annotations();
        }
        let frame = self.selected_frame()?;
        let (_, sel) = self.chosen()?;
        let mut ops = DisplayList::new();
        if let Some(a) = self.annotator() {
            let opts = DrawOptions {
                clip: Some(RectF::from(sel)),
                clean: true,
            };
            a.draw(&mut ops, &opts);
        }
        Some((frame, sel, ops))
    }

    // ----- Recording --------------------------------------------------------------------

    /// The recording session, while recording.
    pub fn record(&self) -> Option<&RecordSession> {
        match &self.session {
            Session::Record(r) => Some(r),
            _ => None,
        }
    }

    /// The recording session, while recording: `None` once the overlay has moved on, so
    /// late results from the recorder change nothing.
    pub fn record_mut(&mut self) -> Option<&mut RecordSession> {
        match &mut self.session {
            Session::Record(r) => Some(r),
            _ => None,
        }
    }

    /// What a selection on the live screens needs: for each screen in `sizes` (the cast's
    /// frame sizes, `None` for screens that are not shared), its scale, its windows in its
    /// own pixels, and how many cast pixels make one frozen pixel (the cast may have a
    /// different resolution than the screenshot).
    fn cast_layout(&self, sizes: &[Option<PxSize>]) -> CastLayout {
        let screens = self
            .desktop
            .as_ref()
            .map(|d| d.screens.clone())
            .unwrap_or_default();
        let mut out = CastLayout::default();
        for (i, size) in sizes.iter().enumerate() {
            let Some(s) = screens.get(i) else {
                out.scales.push(1.0);
                out.windows.push(Vec::new());
                out.cast_per_frozen.push(1.0);
                continue;
            };
            let g = s.output.geometry;
            let k = size.map_or(1.0, |sz| sz.width as f64 / g.width.max(1) as f64);
            out.scales.push(s.output.scale.0 * k);
            out.cast_per_frozen.push(k);
            out.windows.push(
                self.windows
                    .iter()
                    .map(|w| SnapWindow {
                        rect: w.rect.translated(-g.x, -g.y).scaled(k),
                        title: w.title.clone(),
                    })
                    .collect(),
            );
        }
        out
    }

    /// The screencast is running: `sizes[i]` is the frame size of screen `i`, `None` for
    /// screens that are not shared. Windows are moved into each screen's pixels.
    pub fn record_cast_ready(&mut self, sizes: &[Option<PxSize>]) {
        let layout = self.cast_layout(sizes);
        if let Some(r) = self.record_mut() {
            r.cast_ready(sizes, &layout.scales, layout.windows);
        }
    }

    /// The screens could not be shared: back to the Capture menu (still frozen).
    pub fn record_failed(&mut self) {
        if self.state() == OverlayState::Record {
            self.set_session(Session::Menu);
        }
    }

    // ----- Scrolling capture --------------------------------------------------------------

    pub fn scroll(&self) -> Option<&ScrollSession> {
        match &self.session {
            Session::Scroll(s) => Some(s),
            _ => None,
        }
    }

    /// `None` once the overlay has moved on, so late results change nothing.
    pub fn scroll_mut(&mut self) -> Option<&mut ScrollSession> {
        match &mut self.session {
            Session::Scroll(s) => Some(s),
            _ => None,
        }
    }

    /// `Ctrl+L` in the capture tool: scroll the chosen region (FEATURES › 09 › Starting).
    /// False without one.
    pub fn scroll_from_tool(&mut self) -> bool {
        if self.state() != OverlayState::Screenshot {
            return false;
        }
        let Some((screen, rect)) = self.chosen() else {
            return false;
        };
        self.set_session(Session::Scroll(ScrollSession::carrying(screen, rect)));
        true
    }

    /// The screencast for scrolling capture is running (see [`Self::record_cast_ready`]);
    /// `can_auto`: it can turn the wheel.
    pub fn scroll_cast_ready(&mut self, sizes: &[Option<PxSize>], can_auto: bool) {
        let layout = self.cast_layout(sizes);
        if let Some(s) = self.scroll_mut() {
            s.cast_ready(
                sizes,
                &layout.scales,
                layout.windows,
                &layout.cast_per_frozen,
                can_auto,
            );
        }
    }

    /// The screens could not be shared: back to the Capture menu (still frozen).
    pub fn scroll_failed(&mut self) {
        if self.state() == OverlayState::Scroll {
            self.set_session(Session::Menu);
        }
    }

    // ----- Both on the live screens -----------------------------------------------------

    /// Recording or scrolling capture: the selection on the live screens and the area
    /// chosen with it.
    pub fn live(&self) -> Option<(&LiveSelect, Option<(usize, PxRect)>)> {
        match &self.session {
            Session::Record(r) => Some((r.live(), r.region)),
            Session::Scroll(s) => Some((s.live(), s.region)),
            _ => None,
        }
    }

    /// Recording or scrolling capture: the screen with the area (chosen, or being dragged).
    pub fn live_active_screen(&self) -> Option<usize> {
        self.live().and_then(|(l, region)| l.active_screen(region))
    }

    /// Device pixels per logical pixel of `screen`: of the cast while on the live screens.
    pub fn live_scale(&self, screen: usize) -> f64 {
        self.live()
            .and_then(|(l, _)| l.scale(screen))
            .unwrap_or_else(|| self.scale(screen))
    }

    // ----- Grab text and Pick colour --------------------------------------------------------

    /// The region being read, while grabbing text.
    pub fn ocr(&self) -> Option<&OcrSelect> {
        match &self.session {
            Session::Ocr(o) => Some(o),
            _ => None,
        }
    }

    fn ocr_mut(&mut self) -> Option<&mut OcrSelect> {
        match &mut self.session {
            Session::Ocr(o) => Some(o),
            _ => None,
        }
    }

    /// Start dragging a region to read (a new one replaces the last).
    pub fn ocr_press(&mut self, screen: usize, p: PxPoint) {
        if self.state() != OverlayState::Ocr || screen >= self.selects.len() {
            return;
        }
        let p = self.clamp_to_screen(screen, p);
        let next = OcrSelect {
            screen,
            start: Some(p),
            rect: Some(PxRect::from_corners(p, p)),
            ..self.new_ocr()
        };
        self.set_session(Session::Ocr(next));
    }

    pub fn ocr_motion(&mut self, screen: usize, p: PxPoint) {
        let Some(start) = self
            .ocr()
            .filter(|o| o.screen == screen)
            .and_then(|o| o.start)
        else {
            return;
        };
        let p = self.clamp_to_screen(screen, p);
        if let Some(o) = self.ocr_mut() {
            o.rect = Some(PxRect::from_corners(start, p));
        }
    }

    /// Done dragging. Returns what to read (job id, the screen's frame, the region) unless
    /// the region is too small, in which case it is dropped.
    pub fn ocr_release(&mut self, screen: usize, p: PxPoint) -> Option<(u32, Frame, PxRect)> {
        if !self.ocr().is_some_and(OcrSelect::is_dragging) {
            return None;
        }
        self.ocr_motion(screen, p);
        let ocr = self.ocr_mut()?;
        ocr.start = None;
        let (rect, on) = (ocr.rect?, ocr.screen);
        let min = (OCR_MIN * self.scale(on)).round() as u32;
        if rect.width <= min || rect.height <= min {
            self.ocr_mut()?.rect = None;
            return None;
        }
        let frame = self.desktop.as_ref()?.screens.get(on)?.frame.clone();
        let ocr = self.ocr_mut()?;
        ocr.busy = true;
        Some((ocr.job, frame, rect))
    }

    /// Tesseract finished `job`. False if that region is no longer shown.
    pub fn ocr_finished(&mut self, job: u32, result: OcrResult) -> bool {
        match self.ocr_mut() {
            Some(o) if o.job == job => {
                o.busy = false;
                o.result = Some(result);
                true
            }
            _ => false,
        }
    }

    /// "New area": drop the region and its result.
    pub fn ocr_new_area(&mut self) {
        if self.state() == OverlayState::Ocr {
            let next = self.new_ocr();
            self.set_session(Session::Ocr(next));
        }
    }

    /// The colour of one pixel of the frozen `screen` (Pick colour).
    pub fn pixel(&self, screen: usize, p: PxPoint) -> Option<[u8; 4]> {
        self.desktop.as_ref()?.screens.get(screen)?.frame.pixel(p)
    }

    fn clamp_to_screen(&self, screen: usize, p: PxPoint) -> PxPoint {
        let b = self
            .selects
            .get(screen)
            .map(RegionSelect::bounds)
            .unwrap_or_default();
        PxPoint::new(p.x.clamp(b.x, b.right()), p.y.clamp(b.y, b.bottom()))
    }

    // ----- Quick access -----------------------------------------------------------------

    /// The Quick access cards (FEATURES › 05).
    pub fn quick(&self) -> &QuickAccessList {
        &self.quick
    }

    /// Change the cards through `f`; the `QuickAccess` model picks the change up on sync.
    pub fn quick_mut<R>(&mut self, f: impl FnOnce(&mut QuickAccessList) -> R) -> R {
        f(&mut self.quick)
    }

    /// Where the last capture was taken: the screen Quick access shows on without layer
    /// shell (with it, the compositor picks the active screen).
    pub fn quick_screen(&self) -> usize {
        self.quick_screen
    }

    /// A toast for Quick access to show: the overlay that took the capture is gone by then.
    pub fn push_quick_toast(&mut self, toast: crate::captures::Toast) {
        self.quick_toast = Some(toast);
    }

    pub fn take_quick_toast(&mut self) -> Option<crate::captures::Toast> {
        self.quick_toast.take()
    }

    /// A finished capture from the capture tool on `screen`. Returns the cards pushed out
    /// to make room.
    pub fn add_capture(
        &mut self,
        capture: Capture,
        name: String,
        save_path: PathBuf,
        screen: usize,
    ) -> (CardId, Vec<Card>) {
        self.quick_screen = screen;
        self.quick_mut(|q| q.add(capture, name, save_path, SystemTime::now()))
    }

    // ----- annotations ------------------------------------------------------------------

    /// How text is measured in new annotators (Qt font metrics in the app).
    pub fn set_text_measure(&mut self, measure: fn() -> Box<dyn TextMeasure>) {
        self.measure = measure;
    }

    /// Style for the next region's annotations (settings defaults).
    pub fn set_style(&mut self, style: Style) {
        self.style = style;
    }

    /// The style in use: the annotator's, else the one the next annotator gets.
    pub fn style(&self) -> Style {
        self.annotator().map_or(self.style, Annotator::style)
    }

    /// The annotations on the chosen region, once one is chosen.
    pub fn annotator(&self) -> Option<&Annotator> {
        match &self.session {
            Session::Screenshot(a) => a.as_ref(),
            _ => None,
        }
    }

    fn annotator_mut(&mut self) -> Option<&mut Annotator> {
        match &mut self.session {
            Session::Screenshot(a) => a.as_mut(),
            _ => None,
        }
    }

    pub fn annotation_rev(&self) -> u32 {
        self.annotation_rev
    }

    /// Change the annotations through `f`, if a region is chosen. Keeps the next style in
    /// step and tells the canvas to redraw.
    pub fn annotate<R>(&mut self, f: impl FnOnce(&mut Annotator) -> R) -> Option<R> {
        let Session::Screenshot(Some(a)) = &mut self.session else {
            return None;
        };
        let r = f(a);
        self.style = a.style();
        self.bump_annotations();
        Some(r)
    }

    /// What the canvas on `screen` draws: the annotations clipped to the region, plus the
    /// selected shape's outline. Empty for other screens.
    pub fn annotation_scene(&self, screen: usize) -> DisplayList {
        let mut ops = DisplayList::new();
        if let (Some(a), Some((i, sel))) = (self.annotator(), self.chosen())
            && i == screen
        {
            let opts = DrawOptions {
                clip: Some(RectF::from(sel)),
                clean: false,
            };
            a.draw(&mut ops, &opts);
        }
        ops
    }

    fn bump_annotations(&mut self) {
        self.annotation_rev = self.annotation_rev.wrapping_add(1);
    }

    /// A region was just chosen: start annotating it.
    fn ensure_annotator(&mut self) {
        if !matches!(self.session, Session::Screenshot(None)) {
            return;
        }
        let Some((i, _)) = self.chosen() else { return };
        let Some(screen) = self.desktop.as_ref().and_then(|d| d.screens.get(i)) else {
            return;
        };
        let base = screen.frame.clone();
        let unit = screen.output.scale.0;
        self.session = Session::Screenshot(Some(
            Annotator::new(self.style, unit, Some(base), &Tool::CAPTURE)
                .with_measure((self.measure)()),
        ));
        self.bump_annotations();
    }
}

thread_local! {
    static CONTROLLER: RefCell<AppController> = RefCell::default();
}

/// See [`AppController::cast_layout`].
#[derive(Default)]
struct CastLayout {
    scales: Vec<f64>,
    windows: Vec<Vec<SnapWindow>>,
    cast_per_frozen: Vec<f64>,
}

/// Run `f` with the controller. GUI thread only; do not call re-entrantly.
pub fn with<R>(f: impl FnOnce(&mut AppController) -> R) -> R {
    CONTROLLER.with_borrow_mut(f)
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_annotate::Rgba;
    use recap_core::{FrozenScreen, Output, PxSize, Scale};

    fn desktop() -> FrozenDesktop {
        let screen = |name: &str, x: i32| FrozenScreen {
            output: Output {
                name: name.into(),
                geometry: PxRect::new(x, 0, 100, 80),
                scale: Scale(1.0),
            },
            frame: Frame::filled(PxSize::new(100, 80), [1, 2, 3, 255]),
        };
        FrozenDesktop {
            screens: vec![screen("A", 0), screen("B", 100)],
        }
    }

    fn in_screenshot() -> AppController {
        let mut c = AppController::default();
        assert!(c.begin_freeze());
        c.frozen(desktop(), &[], 1);
        assert!(c.choose_mode(Mode::Screenshot));
        c
    }

    #[test]
    fn freeze_then_menu_then_cancel() {
        let mut c = AppController::default();
        assert!(c.begin_freeze());
        assert!(!c.begin_freeze(), "one overlay at a time");
        c.frozen(desktop(), &[], 1);
        assert_eq!(c.state(), OverlayState::Menu);
        assert_eq!(c.menu_screen(), 1);
        assert_eq!(c.escape(), EscapeOutcome::Cancelled);
        assert_eq!(c.state(), OverlayState::Idle);
        assert!(c.desktop().is_none());
    }

    #[test]
    fn menu_follows_pointer_only_while_open() {
        let mut c = AppController::default();
        c.begin_freeze();
        c.frozen(desktop(), &[], 0);
        c.pointer_entered(1);
        assert_eq!(c.menu_screen(), 1);
        c.choose_mode(Mode::Screenshot);
        c.pointer_entered(0);
        assert_eq!(c.menu_screen(), 1);
        assert_eq!(c.focus_screen(), 0, "focus follows the pointer in the tool");
    }

    #[test]
    fn escape_order_in_capture_tool() {
        let mut c = in_screenshot();
        c.select_full(0);
        assert_eq!(c.active_screen(), Some(0));
        assert_eq!(c.escape(), EscapeOutcome::ReselectRegion);
        assert_eq!(c.active_screen(), None);
        assert_eq!(c.escape(), EscapeOutcome::BackToMenu);
        assert_eq!(c.state(), OverlayState::Menu);
        assert_eq!(c.escape(), EscapeOutcome::Cancelled);
    }

    #[test]
    fn selection_crops_frozen_frame() {
        let mut c = in_screenshot();
        assert!(c.selected_frame().is_none());
        c.pointer_pressed(1, PxPoint::new(10, 10));
        c.pointer_moved(1, PxPoint::new(40, 30), false);
        assert!(c.selected_frame().is_none(), "not while dragging");
        c.pointer_released(1, PxPoint::new(40, 30));
        let f = c.selected_frame().unwrap();
        assert_eq!(f.size(), PxSize::new(30, 20));
    }

    #[test]
    fn one_screen_at_a_time() {
        let mut c = in_screenshot();
        c.select_full(0);
        c.pointer_pressed(1, PxPoint::new(10, 10));
        c.pointer_released(1, PxPoint::new(50, 50));
        assert_eq!(c.active_screen(), Some(0));
        assert_eq!(c.select(1).unwrap().phase(), Phase::Select);
    }

    #[test]
    fn windows_become_screen_local() {
        let mut c = AppController::default();
        c.begin_freeze();
        let w = WindowInfo {
            title: "Editor".into(),
            rect: PxRect::new(110, 10, 50, 40),
        };
        c.frozen(desktop(), &[w], 0);
        c.choose_mode(Mode::Screenshot);
        c.pointer_moved(1, PxPoint::new(20, 20), false);
        let hovered = c.select(1).unwrap().hovered_window().unwrap();
        assert_eq!(hovered.rect, PxRect::new(10, 10, 50, 40));
        assert!(c.select(0).unwrap().hovered_window().is_none());
    }

    fn editing() -> AppController {
        let mut c = in_screenshot();
        c.pointer_pressed(0, PxPoint::new(10, 10));
        c.pointer_moved(0, PxPoint::new(90, 70), false);
        c.pointer_released(0, PxPoint::new(90, 70));
        c
    }

    fn drag(c: &mut AppController, a: (i32, i32), b: (i32, i32)) {
        c.pointer_pressed(0, PxPoint::new(a.0, a.1));
        c.pointer_moved(0, PxPoint::new(b.0, b.1), false);
        c.pointer_released(0, PxPoint::new(b.0, b.1));
    }

    #[test]
    fn choosing_a_region_starts_annotating_with_the_style() {
        let mut c = in_screenshot();
        c.set_style(Style {
            tool: Tool::Rect,
            ..Style::default()
        });
        assert!(c.annotator().is_none());
        c.select_full(0);
        let a = c.annotator().unwrap();
        assert_eq!(a.tool(), Tool::Rect);
        assert_eq!(a.base().unwrap().size(), PxSize::new(100, 80));
    }

    #[test]
    fn drags_inside_the_region_draw() {
        let mut c = editing();
        drag(&mut c, (20, 20), (60, 50));
        assert_eq!(c.annotator().unwrap().shapes().len(), 1);
        assert_eq!(
            c.select(0).unwrap().selection(),
            Some(PxRect::new(10, 10, 80, 60)),
            "the region did not move"
        );
    }

    #[test]
    fn presses_outside_the_region_do_nothing() {
        let mut c = editing();
        drag(&mut c, (2, 2), (5, 75));
        assert!(c.annotator().unwrap().shapes().is_empty());
    }

    #[test]
    fn select_tool_on_empty_space_moves_the_region() {
        let mut c = editing();
        drag(&mut c, (20, 20), (60, 50));
        c.annotate(|a| a.set_tool(Tool::Select));
        drag(&mut c, (80, 20), (85, 25));
        assert_eq!(
            c.select(0).unwrap().selection(),
            Some(PxRect::new(15, 15, 80, 60))
        );
        // Over the arrow: the arrow moves instead.
        drag(&mut c, (40, 35), (45, 35));
        assert_eq!(
            c.select(0).unwrap().selection(),
            Some(PxRect::new(15, 15, 80, 60))
        );
        let start = c.annotator().unwrap().shapes()[0].points[0];
        assert_eq!(start, Pt::new(25.0, 20.0));
    }

    #[test]
    fn handles_still_resize_while_annotating() {
        let mut c = editing();
        drag(&mut c, (90, 70), (95, 75));
        assert_eq!(
            c.select(0).unwrap().selection(),
            Some(PxRect::new(10, 10, 85, 65))
        );
        assert!(c.annotator().unwrap().shapes().is_empty());
    }

    #[test]
    fn escape_deselects_before_reselecting() {
        let mut c = editing();
        drag(&mut c, (20, 20), (60, 50));
        c.annotate(|a| a.set_tool(Tool::Select));
        c.pointer_pressed(0, PxPoint::new(40, 35));
        c.pointer_released(0, PxPoint::new(40, 35));
        assert!(c.annotator().unwrap().selected().is_some());
        assert_eq!(c.escape(), EscapeOutcome::Annotation);
        assert!(c.annotator().unwrap().selected().is_none());
        assert_eq!(c.escape(), EscapeOutcome::ReselectRegion);
        assert!(c.annotator().is_none());
        assert_eq!(
            c.style().tool,
            Tool::Select,
            "style carries to the next region"
        );
    }

    #[test]
    fn escape_cancels_typing_first() {
        let mut c = editing();
        c.annotate(|a| a.set_tool(Tool::Text));
        c.pointer_pressed(0, PxPoint::new(30, 30));
        c.pointer_released(0, PxPoint::new(30, 30));
        assert!(c.annotator().unwrap().text_draft().is_some());
        assert_eq!(c.escape(), EscapeOutcome::Annotation);
        assert!(c.annotator().unwrap().text_draft().is_none());
        assert!(c.annotator().unwrap().shapes().is_empty());
    }

    #[test]
    fn flatten_commits_text_and_clips_to_region() {
        let mut c = editing();
        c.annotate(|a| a.set_tool(Tool::Text));
        c.pointer_pressed(0, PxPoint::new(30, 30));
        c.annotate(|a| a.set_text("hi"));
        let (frame, sel, ops) = c.flatten().unwrap();
        assert_eq!(frame.size(), PxSize::new(80, 60));
        assert_eq!(sel, PxRect::new(10, 10, 80, 60));
        assert_eq!(c.annotator().unwrap().shapes().len(), 1);
        assert!(ops.ops.iter().any(|o| matches!(
            o,
            recap_annotate::Op::Clip(r) if *r == RectF::new(10.0, 10.0, 80.0, 60.0)
        )));
    }

    #[test]
    fn canvas_draws_only_on_the_active_screen() {
        let mut c = editing();
        drag(&mut c, (20, 20), (60, 50));
        assert!(!c.annotation_scene(0).is_empty());
        assert!(c.annotation_scene(1).is_empty());
    }

    #[test]
    fn cursor_follows_tool_and_place() {
        let mut c = editing();
        c.pointer_moved(0, PxPoint::new(50, 40), false);
        assert_eq!(c.cursor(0), CursorHint::Crosshair, "arrow tool inside");
        c.pointer_moved(0, PxPoint::new(30, 2), false);
        assert_eq!(c.cursor(0), CursorHint::Arrow, "outside the region");
        c.pointer_moved(0, PxPoint::new(90, 70), false);
        assert_eq!(c.cursor(0), CursorHint::ResizeDiagonalDown);
        c.annotate(|a| a.set_tool(Tool::Text));
        c.pointer_moved(0, PxPoint::new(50, 40), false);
        assert_eq!(c.cursor(0), CursorHint::Text);
        c.annotate(|a| a.set_tool(Tool::Select));
        assert_eq!(c.cursor(0), CursorHint::Grab);
    }

    #[test]
    fn shape_handles_win_over_region_handles() {
        let mut c = editing();
        // An arrow ending right by the region's south-east handle (90, 70).
        drag(&mut c, (20, 20), (88, 68));
        c.annotate(|a| a.set_tool(Tool::Select));
        drag(&mut c, (50, 45), (50, 45));
        assert!(c.annotator().unwrap().selected().is_some());
        c.pointer_moved(0, PxPoint::new(88, 68), false);
        assert_eq!(c.cursor(0), CursorHint::Crosshair, "the arrow's end handle");
        drag(&mut c, (88, 68), (60, 30));
        let shape = &c.annotator().unwrap().shapes()[0];
        assert_eq!(shape.points[1], Pt::new(60.0, 30.0));
        assert_eq!(
            c.select(0).unwrap().selection(),
            Some(PxRect::new(10, 10, 80, 60)),
            "the region is unchanged"
        );
    }

    #[test]
    fn revision_moves_with_changes() {
        let mut c = editing();
        let r0 = c.annotation_rev();
        c.pointer_moved(0, PxPoint::new(50, 40), false);
        assert_eq!(c.annotation_rev(), r0, "hovering redraws nothing");
        drag(&mut c, (20, 20), (60, 50));
        assert_ne!(c.annotation_rev(), r0);
    }

    #[test]
    fn captures_go_to_quick_access_on_their_screen() {
        let mut c = editing();
        let frame = c.selected_frame().unwrap();
        let capture = Capture::Image {
            path: None,
            frame: Arc::new(frame),
        };
        c.close();
        let (id, pushed_out) = c.add_capture(capture, "Shot.png".into(), "/tmp/Shot.png".into(), 1);
        assert!(pushed_out.is_empty());
        assert_eq!(c.quick_screen(), 1);
        assert_eq!(c.quick().get(id).unwrap().name, "Shot.png");
        let t = crate::captures::Toast::ok("Copied", "check");
        c.push_quick_toast(t.clone());
        assert_eq!(c.take_quick_toast(), Some(t));
        assert_eq!(c.take_quick_toast(), None);
    }

    #[test]
    fn quick_access_survives_the_overlay() {
        let mut c = editing();
        let capture = Capture::Image {
            path: None,
            frame: Arc::new(c.selected_frame().unwrap()),
        };
        c.add_capture(capture, "A.png".into(), "/tmp/A.png".into(), 0);
        c.close();
        assert_eq!(c.quick().len(), 1);
    }

    fn in_mode(mode: Mode) -> AppController {
        let mut c = AppController::default();
        c.begin_freeze();
        c.frozen(desktop(), &[], 0);
        assert!(c.choose_mode(mode));
        c
    }

    #[test]
    fn grab_text_reads_a_dragged_region() {
        let mut c = in_mode(Mode::Ocr);
        assert_eq!(c.state(), OverlayState::Ocr);
        c.ocr_press(1, PxPoint::new(10, 10));
        c.ocr_motion(1, PxPoint::new(60, 40));
        assert!(c.ocr().unwrap().is_dragging());
        let (job, frame, rect) = c.ocr_release(1, PxPoint::new(60, 40)).unwrap();
        assert_eq!(rect, PxRect::new(10, 10, 50, 30));
        assert_eq!(frame.size(), PxSize::new(100, 80));
        assert!(c.ocr().unwrap().busy);
        assert!(c.ocr_finished(job, OcrResult::default()));
        assert!(!c.ocr().unwrap().busy && c.ocr().unwrap().result.is_some());
        assert_eq!(c.focus_screen(), 1, "focus stays with the region");
    }

    #[test]
    fn tiny_regions_and_stale_results_are_dropped() {
        let mut c = in_mode(Mode::Ocr);
        c.ocr_press(0, PxPoint::new(10, 10));
        assert!(
            c.ocr_release(0, PxPoint::new(15, 40)).is_none(),
            "5 px wide"
        );
        assert!(c.ocr().unwrap().rect.is_none());
        c.ocr_press(0, PxPoint::new(10, 10));
        let (old, ..) = c.ocr_release(0, PxPoint::new(50, 50)).unwrap();
        c.ocr_new_area();
        assert!(
            !c.ocr_finished(old, OcrResult::default()),
            "that region is gone"
        );
        assert!(c.ocr().unwrap().result.is_none());
    }

    #[test]
    fn results_from_an_earlier_grab_text_session_are_dropped() {
        let mut c = in_mode(Mode::Ocr);
        c.ocr_press(0, PxPoint::new(10, 10));
        let (old, ..) = c.ocr_release(0, PxPoint::new(50, 50)).unwrap();
        assert_eq!(c.escape(), EscapeOutcome::BackToMenu);
        assert!(c.ocr().is_none(), "the session went with the mode");
        assert!(c.choose_mode(Mode::Ocr));
        assert!(!c.ocr_finished(old, OcrResult::default()));
        assert!(c.ocr().unwrap().result.is_none());
    }

    #[test]
    fn late_recorder_results_after_close_change_nothing() {
        let mut c = recording();
        c.close();
        assert!(c.record_mut().is_none());
        // What a recorder completion does when it arrives after the overlay closed.
        if let Some(r) = c.record_mut() {
            r.phase = RecPhase::Live;
        }
        assert_eq!(c.state(), OverlayState::Idle);
        assert!(c.begin_freeze());
        c.frozen(desktop(), &[], 0);
        assert!(c.choose_mode(Mode::Record));
        assert_eq!(c.record().unwrap().phase, RecPhase::Starting);
    }

    #[test]
    fn leaving_a_screenshot_keeps_its_style() {
        let mut c = in_screenshot();
        c.select_full(0);
        let green = Rgba::parse_hex("#3ddc97").unwrap();
        c.annotate(|a| a.set_colour(green));
        assert_eq!(c.escape(), EscapeOutcome::ReselectRegion);
        assert!(c.annotator().is_none());
        assert_eq!(c.style().colour, green);
        assert_eq!(c.escape(), EscapeOutcome::BackToMenu);
        assert!(c.choose_mode(Mode::Screenshot));
        c.select_full(1);
        assert_eq!(c.annotator().unwrap().style().colour, green);
    }

    #[test]
    fn regions_stay_on_the_screen() {
        let mut c = in_mode(Mode::Ocr);
        c.ocr_press(0, PxPoint::new(50, 50));
        let (_, _, rect) = c.ocr_release(0, PxPoint::new(500, -20)).unwrap();
        assert_eq!(rect, PxRect::new(50, 0, 50, 50));
    }

    #[test]
    fn escape_from_either_mode_returns_to_the_menu() {
        for mode in [Mode::Ocr, Mode::Colour] {
            let mut c = in_mode(mode);
            assert_eq!(c.escape(), EscapeOutcome::BackToMenu);
            assert_eq!(c.state(), OverlayState::Menu);
        }
    }

    #[test]
    fn colour_reads_frozen_pixels() {
        let c = in_mode(Mode::Colour);
        assert_eq!(c.pixel(0, PxPoint::new(5, 5)), Some([1, 2, 3, 255]));
        assert_eq!(c.pixel(0, PxPoint::new(500, 5)), None);
    }

    fn recording() -> AppController {
        let mut c = in_mode(Mode::Record);
        assert_eq!(c.record().unwrap().phase, RecPhase::Starting);
        c.record_cast_ready(&[Some(PxSize::new(100, 80)), None]);
        assert_eq!(c.record().unwrap().phase, RecPhase::Select);
        c
    }

    #[test]
    fn recording_esc_order() {
        let mut c = recording();
        assert!(c.record_mut().unwrap().select_full(0));
        assert_eq!(c.record().unwrap().phase, RecPhase::Countdown);
        assert_eq!(
            c.escape(),
            EscapeOutcome::ReselectRegion,
            "Esc in the countdown"
        );
        assert_eq!(c.record().unwrap().phase, RecPhase::Select);
        c.record_mut().unwrap().select_full(0);
        c.record_mut().unwrap().phase = RecPhase::Live;
        assert_eq!(c.escape(), EscapeOutcome::Discard, "Esc while recording");
        assert_eq!(c.record().unwrap().phase, RecPhase::Select);
        assert_eq!(c.escape(), EscapeOutcome::Cancelled);
        assert_eq!(c.state(), OverlayState::Idle);
    }

    #[test]
    fn recording_only_on_shared_screens() {
        let mut c = recording();
        assert!(!c.record_mut().unwrap().select_full(1));
        assert!(
            c.record().unwrap().live().is_shared(0) && !c.record().unwrap().live().is_shared(1)
        );
        c.record_mut().unwrap().select_full(0);
        assert_eq!(c.focus_screen(), 0);
    }

    #[test]
    fn refused_screencast_returns_to_the_menu() {
        let mut c = in_mode(Mode::Record);
        c.record_failed();
        assert_eq!(c.state(), OverlayState::Menu);
        assert!(c.desktop().is_some(), "still frozen");
    }

    #[test]
    fn saving_ignores_escape() {
        let mut c = recording();
        c.record_mut().unwrap().select_full(0);
        c.record_mut().unwrap().phase = RecPhase::Saving;
        assert_eq!(c.escape(), EscapeOutcome::Ignored);
    }

    fn scrolling() -> AppController {
        let mut c = in_mode(Mode::Scroll);
        assert_eq!(c.scroll().unwrap().phase, ScrollPhase::Starting);
        c.scroll_cast_ready(&[Some(PxSize::new(100, 80)), None], true);
        assert_eq!(c.scroll().unwrap().phase, ScrollPhase::Select);
        c
    }

    #[test]
    fn scrolling_capture_esc_order() {
        let mut c = scrolling();
        let s = c.scroll_mut().unwrap();
        s.press(0, PxPoint::new(10, 10));
        s.motion(0, PxPoint::new(90, 70));
        s.release(0, PxPoint::new(90, 70));
        assert_eq!(c.scroll().unwrap().phase, ScrollPhase::Capturing);
        assert_eq!(c.live().unwrap().1, Some((0, PxRect::new(10, 10, 80, 60))));
        assert_eq!(c.focus_screen(), 0);
        assert_eq!(
            c.escape(),
            EscapeOutcome::ReselectRegion,
            "Esc while capturing"
        );
        assert_eq!(c.scroll().unwrap().phase, ScrollPhase::Select);
        assert_eq!(c.escape(), EscapeOutcome::Refreeze, "Esc while choosing");
        assert_eq!(c.state(), OverlayState::Idle);
        assert!(c.desktop().is_none(), "frozen again from scratch");
    }

    #[test]
    fn scrolling_capture_carries_the_capture_tool_region() {
        let mut c = in_mode(Mode::Screenshot);
        assert!(!c.scroll_from_tool(), "no region yet");
        drag(&mut c, (20, 10), (80, 60));
        assert!(c.scroll_from_tool());
        assert_eq!(c.state(), OverlayState::Scroll);
        // The cast has twice the resolution of the frozen screen.
        c.scroll_cast_ready(&[Some(PxSize::new(200, 160)), None], false);
        let s = c.scroll().unwrap();
        assert_eq!(s.phase, ScrollPhase::Capturing);
        assert_eq!(s.region, Some((0, PxRect::new(40, 20, 120, 100))));
        assert!(!s.can_auto);
        assert_eq!(c.live_scale(0), 2.0);
    }

    #[test]
    fn refused_scrolling_capture_returns_to_the_menu() {
        let mut c = in_mode(Mode::Scroll);
        assert_eq!(
            c.escape(),
            EscapeOutcome::Cancelled,
            "Esc while the portal asks"
        );
        let mut c = in_mode(Mode::Scroll);
        c.scroll_failed();
        assert_eq!(c.state(), OverlayState::Menu);
        assert!(c.desktop().is_some(), "still frozen");
    }
}
