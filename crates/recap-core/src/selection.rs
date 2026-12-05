//! Region selection for the capture tool (FEATURES › 02 › Region selection, Edit phase).
//!
//! Pure logic in device pixels, local to one screen: `(0, 0)` is the screen's top-left
//! corner. The bridge converts pointer positions from logical pixels before calling in.

use crate::geometry::{PxPoint, PxRect};

/// A drag shorter than this (logical px, either side) selects the window under the
/// cursor or the full screen instead.
pub const MIN_DRAG: f64 = 6.0;
/// How close (logical px) the pointer must be to a handle to grab it.
pub const HANDLE_RADIUS: f64 = 9.0;

/// One of the 8 resize handles around the selection.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Handle {
    NW,
    N,
    NE,
    E,
    SE,
    S,
    SW,
    W,
}

impl Handle {
    pub const ALL: [Handle; 8] = [
        Handle::NW,
        Handle::N,
        Handle::NE,
        Handle::E,
        Handle::SE,
        Handle::S,
        Handle::SW,
        Handle::W,
    ];

    /// Where the handle sits on `r`.
    pub fn point(self, r: &PxRect) -> PxPoint {
        let cx = r.x + r.width as i32 / 2;
        let cy = r.y + r.height as i32 / 2;
        match self {
            Handle::NW => PxPoint::new(r.x, r.y),
            Handle::N => PxPoint::new(cx, r.y),
            Handle::NE => PxPoint::new(r.right(), r.y),
            Handle::E => PxPoint::new(r.right(), cy),
            Handle::SE => PxPoint::new(r.right(), r.bottom()),
            Handle::S => PxPoint::new(cx, r.bottom()),
            Handle::SW => PxPoint::new(r.x, r.bottom()),
            Handle::W => PxPoint::new(r.x, cy),
        }
    }

    fn moves_left(self) -> bool {
        matches!(self, Handle::NW | Handle::W | Handle::SW)
    }
    fn moves_right(self) -> bool {
        matches!(self, Handle::NE | Handle::E | Handle::SE)
    }
    fn moves_top(self) -> bool {
        matches!(self, Handle::NW | Handle::N | Handle::NE)
    }
    fn moves_bottom(self) -> bool {
        matches!(self, Handle::SW | Handle::S | Handle::SE)
    }

    pub fn cursor(self) -> CursorHint {
        match self {
            Handle::N | Handle::S => CursorHint::ResizeVertical,
            Handle::E | Handle::W => CursorHint::ResizeHorizontal,
            Handle::NW | Handle::SE => CursorHint::ResizeDiagonalDown,
            Handle::NE | Handle::SW => CursorHint::ResizeDiagonalUp,
        }
    }
}

/// The pointer shape for the current context ("Cursor changes by context", FEATURES › 02).
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum CursorHint {
    Arrow,
    Crosshair,
    ResizeVertical,
    ResizeHorizontal,
    /// `\` diagonal: NW and SE handles.
    ResizeDiagonalDown,
    /// `/` diagonal: NE and SW handles.
    ResizeDiagonalUp,
    Grab,
    Grabbing,
    /// Over an annotation that can be moved.
    Move,
    /// The Text tool.
    Text,
}

/// An application window that a click can snap to, in the same local device pixels.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct SnapWindow {
    pub rect: PxRect,
    pub title: String,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Phase {
    /// Choosing a region: crosshair, window snapping, drag.
    Select,
    /// A region is chosen: handles, move, toolbar.
    Edit,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
enum Drag {
    Select { start: PxPoint },
    Move { start: PxPoint, orig: PxRect },
    Resize { handle: Handle, orig: PxRect },
}

/// The selection state of one screen.
#[derive(Debug, Clone)]
pub struct RegionSelect {
    bounds: PxRect,
    /// Device pixels per logical pixel, for the logical-pixel thresholds.
    scale: f64,
    /// Topmost first.
    windows: Vec<SnapWindow>,
    phase: Phase,
    selection: Option<PxRect>,
    drag: Option<Drag>,
    pointer: Option<PxPoint>,
}

impl RegionSelect {
    /// `bounds` is the screen in local device pixels, normally `(0, 0, w, h)`.
    pub fn new(bounds: PxRect, scale: f64, windows: Vec<SnapWindow>) -> Self {
        let windows = windows
            .into_iter()
            .filter_map(|w| {
                Some(SnapWindow {
                    rect: w.rect.intersect(&bounds)?,
                    title: w.title,
                })
            })
            .collect();
        Self {
            bounds,
            scale: if scale > 0.0 { scale } else { 1.0 },
            windows,
            phase: Phase::Select,
            selection: None,
            drag: None,
            pointer: None,
        }
    }

    pub fn bounds(&self) -> PxRect {
        self.bounds
    }
    pub fn phase(&self) -> Phase {
        self.phase
    }
    /// The chosen or in-progress region.
    pub fn selection(&self) -> Option<PxRect> {
        self.selection
    }
    pub fn pointer(&self) -> Option<PxPoint> {
        self.pointer
    }
    pub fn is_dragging(&self) -> bool {
        self.drag.is_some()
    }

    /// The window a click would snap to: only while choosing, and only before a drag.
    pub fn hovered_window(&self) -> Option<&SnapWindow> {
        if self.phase != Phase::Select || self.drag.is_some() {
            return None;
        }
        let p = self.pointer?;
        self.windows.iter().find(|w| w.rect.contains(p))
    }

    /// The handle under `p`, if any (edit phase only).
    pub fn handle_at(&self, p: PxPoint) -> Option<Handle> {
        let sel = self.selection.filter(|_| self.phase == Phase::Edit)?;
        let r = HANDLE_RADIUS * self.scale;
        Handle::ALL.into_iter().find(|h| {
            let hp = h.point(&sel);
            ((p.x - hp.x).abs() as f64) < r && ((p.y - hp.y).abs() as f64) < r
        })
    }

    pub fn cursor(&self) -> CursorHint {
        match (self.phase, self.drag) {
            (Phase::Select, _) => CursorHint::Crosshair,
            (Phase::Edit, Some(Drag::Move { .. })) => CursorHint::Grabbing,
            (Phase::Edit, Some(Drag::Resize { handle, .. })) => handle.cursor(),
            (Phase::Edit, _) => {
                let Some(p) = self.pointer else {
                    return CursorHint::Arrow;
                };
                if let Some(h) = self.handle_at(p) {
                    h.cursor()
                } else if self.selection.is_some_and(|s| s.contains(p)) {
                    CursorHint::Grab
                } else {
                    CursorHint::Arrow
                }
            }
        }
    }

    pub fn press(&mut self, p: PxPoint) {
        let p = self.clamp_point(p);
        self.pointer = Some(p);
        match self.phase {
            Phase::Select => {
                self.selection = None;
                self.drag = Some(Drag::Select { start: p });
            }
            Phase::Edit => {
                let Some(sel) = self.selection else { return };
                if let Some(handle) = self.handle_at(p) {
                    self.drag = Some(Drag::Resize { handle, orig: sel });
                } else if sel.contains(p) {
                    self.drag = Some(Drag::Move {
                        start: p,
                        orig: sel,
                    });
                }
            }
        }
    }

    /// Pointer motion, with or without a button held.
    pub fn motion(&mut self, p: PxPoint) {
        let raw = p;
        let p = self.clamp_point(p);
        self.pointer = Some(p);
        match self.drag {
            None => {}
            Some(Drag::Select { start }) => {
                self.selection = Some(PxRect::from_corners(start, p));
            }
            Some(Drag::Move { start, orig }) => {
                // Unclamped delta, so the region slides along an edge instead of sticking.
                let moved = orig.translated(raw.x - start.x, raw.y - start.y);
                self.selection = Some(moved.clamp_into(&self.bounds));
            }
            Some(Drag::Resize { handle, orig }) => {
                let (mut l, mut t, mut r, mut b) = (orig.x, orig.y, orig.right(), orig.bottom());
                if handle.moves_left() {
                    l = p.x;
                }
                if handle.moves_right() {
                    r = p.x;
                }
                if handle.moves_top() {
                    t = p.y;
                }
                if handle.moves_bottom() {
                    b = p.y;
                }
                let mut rect = PxRect::from_corners(PxPoint::new(l, t), PxPoint::new(r, b));
                rect.width = rect.width.max(1);
                rect.height = rect.height.max(1);
                self.selection = Some(rect.clamp_into(&self.bounds));
            }
        }
    }

    pub fn release(&mut self, p: PxPoint) {
        self.motion(p);
        let Some(drag) = self.drag.take() else { return };
        if let Drag::Select { .. } = drag {
            let min = (MIN_DRAG * self.scale).round() as u32;
            let tiny = self
                .selection
                .is_none_or(|s| s.width < min || s.height < min);
            if tiny {
                // A click: the window under it, or the full screen.
                self.selection = Some(
                    self.windows
                        .iter()
                        .find(|w| w.rect.contains(self.clamp_point(p)))
                        .map_or(self.bounds, |w| w.rect),
                );
            }
            self.phase = Phase::Edit;
        }
    }

    /// `Space`: select the whole screen.
    pub fn select_full(&mut self) {
        self.drag = None;
        self.selection = Some(self.bounds);
        self.phase = Phase::Edit;
    }

    /// Back to choosing a region.
    pub fn reset(&mut self) {
        self.drag = None;
        self.selection = None;
        self.phase = Phase::Select;
    }

    /// Clamp into the screen; the right and bottom edges themselves are allowed so a drag
    /// to the corner covers the last pixel.
    fn clamp_point(&self, p: PxPoint) -> PxPoint {
        PxPoint::new(
            p.x.clamp(self.bounds.x, self.bounds.right()),
            p.y.clamp(self.bounds.y, self.bounds.bottom()),
        )
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const SCREEN: PxRect = PxRect::new(0, 0, 1920, 1080);

    fn rs() -> RegionSelect {
        RegionSelect::new(SCREEN, 1.0, vec![])
    }

    fn p(x: i32, y: i32) -> PxPoint {
        PxPoint::new(x, y)
    }

    fn drag(s: &mut RegionSelect, a: PxPoint, b: PxPoint) {
        s.press(a);
        s.motion(b);
        s.release(b);
    }

    #[test]
    fn drag_selects_region_in_any_direction() {
        let mut s = rs();
        s.press(p(300, 200));
        s.motion(p(100, 50));
        assert_eq!(s.selection(), Some(PxRect::new(100, 50, 200, 150)));
        assert_eq!(s.phase(), Phase::Select);
        s.release(p(100, 50));
        assert_eq!(s.phase(), Phase::Edit);
        assert_eq!(s.selection(), Some(PxRect::new(100, 50, 200, 150)));
    }

    #[test]
    fn drag_is_clamped_to_screen() {
        let mut s = rs();
        drag(&mut s, p(1900, 1000), p(2500, 1500));
        assert_eq!(s.selection(), Some(PxRect::new(1900, 1000, 20, 80)));
    }

    #[test]
    fn click_selects_full_screen() {
        let mut s = rs();
        drag(&mut s, p(500, 500), p(503, 520));
        assert_eq!(s.selection(), Some(SCREEN));
    }

    #[test]
    fn min_drag_scales_with_hidpi() {
        let mut s = RegionSelect::new(SCREEN, 2.0, vec![]);
        // 10 device px is only 5 logical px at 2×: still a click.
        drag(&mut s, p(500, 500), p(510, 510));
        assert_eq!(s.selection(), Some(SCREEN));
        let mut s = RegionSelect::new(SCREEN, 2.0, vec![]);
        drag(&mut s, p(500, 500), p(512, 512));
        assert_eq!(s.selection(), Some(PxRect::new(500, 500, 12, 12)));
    }

    #[test]
    fn click_snaps_to_topmost_window() {
        let windows = vec![
            SnapWindow {
                rect: PxRect::new(100, 100, 400, 300),
                title: "Top".into(),
            },
            SnapWindow {
                rect: PxRect::new(0, 0, 800, 600),
                title: "Below".into(),
            },
        ];
        let mut s = RegionSelect::new(SCREEN, 1.0, windows);
        s.motion(p(150, 150));
        assert_eq!(s.hovered_window().unwrap().title, "Top");
        s.motion(p(700, 500));
        assert_eq!(s.hovered_window().unwrap().title, "Below");
        drag(&mut s, p(150, 150), p(152, 151));
        assert_eq!(s.selection(), Some(PxRect::new(100, 100, 400, 300)));
        assert!(
            s.hovered_window().is_none(),
            "no hover outline in edit phase"
        );
    }

    #[test]
    fn windows_are_clipped_to_screen() {
        let w = SnapWindow {
            rect: PxRect::new(1800, -50, 400, 300),
            title: "Edge".into(),
        };
        let mut s = RegionSelect::new(SCREEN, 1.0, vec![w]);
        drag(&mut s, p(1850, 10), p(1850, 10));
        assert_eq!(s.selection(), Some(PxRect::new(1800, 0, 120, 250)));
    }

    #[test]
    fn space_selects_full_screen() {
        let mut s = rs();
        s.select_full();
        assert_eq!(s.phase(), Phase::Edit);
        assert_eq!(s.selection(), Some(SCREEN));
    }

    #[test]
    fn move_stays_on_screen() {
        let mut s = rs();
        drag(&mut s, p(100, 100), p(300, 200));
        assert_eq!(s.cursor(), CursorHint::ResizeDiagonalDown); // still on the SE handle
        s.motion(p(200, 150));
        assert_eq!(s.cursor(), CursorHint::Grab);
        s.press(p(200, 150));
        assert_eq!(s.cursor(), CursorHint::Grabbing);
        s.motion(p(150, 100));
        assert_eq!(s.selection(), Some(PxRect::new(50, 50, 200, 100)));
        s.motion(p(-500, 150));
        assert_eq!(s.selection(), Some(PxRect::new(0, 100, 200, 100)));
        s.release(p(-500, 150));
        assert_eq!(s.selection(), Some(PxRect::new(0, 100, 200, 100)));
    }

    #[test]
    fn resize_from_each_side() {
        let mut s = rs();
        drag(&mut s, p(100, 100), p(300, 200));
        // East edge handle sits at (300, 150).
        s.motion(p(302, 152));
        assert_eq!(s.cursor(), CursorHint::ResizeHorizontal);
        s.press(p(302, 152));
        s.motion(p(400, 999));
        assert_eq!(s.selection(), Some(PxRect::new(100, 100, 300, 100)));
        s.release(p(400, 999));
        // NW corner past SE flips the rectangle instead of going negative.
        s.press(p(100, 100));
        s.motion(p(500, 300));
        assert_eq!(s.selection(), Some(PxRect::new(400, 200, 100, 100)));
    }

    #[test]
    fn press_outside_selection_does_nothing() {
        let mut s = rs();
        drag(&mut s, p(100, 100), p(300, 200));
        s.press(p(800, 800));
        s.motion(p(900, 900));
        assert_eq!(s.selection(), Some(PxRect::new(100, 100, 200, 100)));
        assert!(!s.is_dragging());
    }

    #[test]
    fn reset_returns_to_select() {
        let mut s = rs();
        s.select_full();
        s.reset();
        assert_eq!(s.phase(), Phase::Select);
        assert!(s.selection().is_none());
        assert_eq!(s.cursor(), CursorHint::Crosshair);
    }
}
