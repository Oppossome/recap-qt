//! [`AppController`]: the overlay state machine (architecture §05). It owns the
//! [`FrozenDesktop`] while an overlay is up and the region selection of each screen.
//!
//! Pure Rust and GUI-thread only. The `Overlay` bridge drives it and shows its state; the
//! `FrozenScreen` items read the frames through [`with`].
//!
//! ```text
//! Idle ──start──▶ Freezing ──frozen──▶ Menu ──1──▶ Screenshot ──Copy/Save──▶ Idle
//!                     │                 │  ◀──Esc──    │
//!                     └──failed──▶ Idle └──Esc──▶ Idle  (Esc in edit phase: back to select)
//! ```

use std::cell::RefCell;
use std::sync::Arc;

use recap_capture::WindowInfo;
use recap_core::selection::{Phase, RegionSelect, SnapWindow};
use recap_core::{Frame, FrozenDesktop, PxPoint, PxRect};

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum OverlayState {
    Idle,
    Freezing,
    Menu,
    Screenshot,
}

impl OverlayState {
    pub fn id(self) -> &'static str {
        match self {
            OverlayState::Idle => "idle",
            OverlayState::Freezing => "freezing",
            OverlayState::Menu => "menu",
            OverlayState::Screenshot => "screenshot",
        }
    }
}

/// A mode card in the Capture menu.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Mode {
    Screenshot,
    Record,
    Ocr,
    Colour,
}

impl Mode {
    pub fn from_id(id: &str) -> Option<Mode> {
        Some(match id {
            "screenshot" => Mode::Screenshot,
            "record" => Mode::Record,
            "ocr" => Mode::Ocr,
            "colour" => Mode::Colour,
            _ => return None,
        })
    }

    pub fn label(self) -> &'static str {
        match self {
            Mode::Screenshot => "Screenshot",
            Mode::Record => "Recording",
            Mode::Ocr => "Grab text",
            Mode::Colour => "Pick colour",
        }
    }
}

/// What `Esc` did.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum EscapeOutcome {
    /// A selection went back to region select.
    ReselectRegion,
    /// The capture tool closed; the menu is back.
    BackToMenu,
    /// The overlay closed; screens are unfrozen.
    Cancelled,
    Ignored,
}

pub struct AppController {
    state: OverlayState,
    desktop: Option<Arc<FrozenDesktop>>,
    /// One per screen of `desktop`, same order.
    selects: Vec<RegionSelect>,
    /// Bumped whenever `desktop` changes, so views know to reload.
    generation: u32,
    menu_screen: usize,
    pointer_screen: Option<usize>,
    can_snap: bool,
}

impl Default for AppController {
    fn default() -> Self {
        Self {
            state: OverlayState::Idle,
            desktop: None,
            selects: Vec::new(),
            generation: 0,
            menu_screen: 0,
            pointer_screen: None,
            can_snap: false,
        }
    }
}

impl AppController {
    pub fn state(&self) -> OverlayState {
        self.state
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
        match self.state {
            OverlayState::Screenshot => self
                .active_screen()
                .or(self.pointer_screen)
                .unwrap_or(self.menu_screen),
            _ => self.menu_screen,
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
        if self.state != OverlayState::Idle {
            return false;
        }
        self.state = OverlayState::Freezing;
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
        self.menu_screen = menu_screen.min(desktop.screens.len().saturating_sub(1));
        self.desktop = Some(Arc::new(desktop));
        self.generation = self.generation.wrapping_add(1);
        self.pointer_screen = None;
        self.state = OverlayState::Menu;
    }

    pub fn freeze_failed(&mut self) {
        self.close();
    }

    /// Leave the overlay and drop the frozen frames.
    pub fn close(&mut self) {
        self.state = OverlayState::Idle;
        self.desktop = None;
        self.selects.clear();
        self.generation = self.generation.wrapping_add(1);
        self.pointer_screen = None;
    }

    /// A mode card was chosen. Returns false for modes that are not built yet.
    pub fn choose_mode(&mut self, mode: Mode) -> bool {
        if self.state != OverlayState::Menu {
            return false;
        }
        match mode {
            Mode::Screenshot => {
                self.selects.iter_mut().for_each(RegionSelect::reset);
                self.state = OverlayState::Screenshot;
                true
            }
            Mode::Record | Mode::Ocr | Mode::Colour => false,
        }
    }

    pub fn escape(&mut self) -> EscapeOutcome {
        match self.state {
            OverlayState::Menu => {
                self.close();
                EscapeOutcome::Cancelled
            }
            OverlayState::Screenshot => {
                if let Some(i) = self.active_screen() {
                    self.selects[i].reset();
                    EscapeOutcome::ReselectRegion
                } else {
                    self.state = OverlayState::Menu;
                    EscapeOutcome::BackToMenu
                }
            }
            OverlayState::Idle | OverlayState::Freezing => EscapeOutcome::Ignored,
        }
    }

    /// The pointer entered `screen`. The menu follows it while it is open.
    pub fn pointer_entered(&mut self, screen: usize) {
        if screen >= self.selects.len() {
            return;
        }
        self.pointer_screen = Some(screen);
        if self.state == OverlayState::Menu {
            self.menu_screen = screen;
        }
    }

    pub fn pointer_moved(&mut self, screen: usize, p: PxPoint) {
        self.pointer_entered(screen);
        if self.state != OverlayState::Screenshot {
            return;
        }
        match self.active_screen() {
            // While one screen has the selection, others only track the pointer.
            Some(a) if a != screen => {}
            _ => {
                if let Some(s) = self.selects.get_mut(screen) {
                    s.motion(p);
                }
            }
        }
    }

    pub fn pointer_pressed(&mut self, screen: usize, p: PxPoint) {
        if self.state != OverlayState::Screenshot || screen >= self.selects.len() {
            return;
        }
        match self.active_screen() {
            // Selections across monitors are not supported (§10): a press on another
            // screen is ignored while one has a region.
            Some(a) if a != screen => {}
            _ => self.selects[screen].press(p),
        }
    }

    pub fn pointer_released(&mut self, screen: usize, p: PxPoint) {
        if self.state != OverlayState::Screenshot {
            return;
        }
        if let Some(s) = self.selects.get_mut(screen)
            && s.is_dragging()
        {
            s.release(p);
        }
    }

    /// `Space` on `screen`: select all of it.
    pub fn select_full(&mut self, screen: usize) {
        if self.state != OverlayState::Screenshot || self.active_screen().is_some() {
            return;
        }
        if let Some(s) = self.selects.get_mut(screen) {
            s.select_full();
        }
    }

    /// The chosen region cut from the frozen screen, ready to copy or save.
    pub fn selected_frame(&self) -> Option<Frame> {
        let i = self.active_screen()?;
        let sel = self.selects[i].selection()?;
        if self.selects[i].phase() != Phase::Edit {
            return None;
        }
        self.desktop.as_ref()?.screens.get(i)?.frame.crop(sel)
    }
}

thread_local! {
    static CONTROLLER: RefCell<AppController> = RefCell::default();
}

/// Run `f` with the controller. GUI thread only; do not call re-entrantly.
pub fn with<R>(f: impl FnOnce(&mut AppController) -> R) -> R {
    CONTROLLER.with_borrow_mut(f)
}

#[cfg(test)]
mod tests {
    use super::*;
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
    fn unbuilt_modes_stay_in_menu() {
        let mut c = AppController::default();
        c.begin_freeze();
        c.frozen(desktop(), &[], 0);
        assert!(!c.choose_mode(Mode::Ocr));
        assert_eq!(c.state(), OverlayState::Menu);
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
        c.pointer_moved(1, PxPoint::new(40, 30));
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
        c.pointer_moved(1, PxPoint::new(20, 20));
        let hovered = c.select(1).unwrap().hovered_window().unwrap();
        assert_eq!(hovered.rect, PxRect::new(10, 10, 50, 40));
        assert!(c.select(0).unwrap().hovered_window().is_none());
    }
}
