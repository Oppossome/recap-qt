//! [`Annotator`]: the shapes on one image plus the tool state, selection and undo history
//! (the `Annotator` class in `annotate.js`).
//!
//! Input arrives in the image's device pixels. The caller decides which presses belong to
//! the annotator (e.g. the capture tool keeps presses on its resize handles and outside the
//! selection for itself).

use recap_core::selection::CursorHint;
use recap_core::settings::{AnnotationDefaults, Stroke};
use recap_core::{Frame, PxRect, PxSize};

use crate::colour::Rgba;
use crate::geom::{Pt, RectF};
use crate::painter::{ApproxMeasure, Painter, Pen, TextMeasure};
use crate::path::Path;
use crate::shape::{Handle, Shape, ShapeKind, snap_45, square_from};
use crate::tool::Tool;

/// Stroke sizes: Thin, Medium, Thick.
pub const STROKE_SIZES: [f64; 3] = [
    Stroke::Thin.width() as f64,
    Stroke::Medium.width() as f64,
    Stroke::Thick.width() as f64,
];
/// Undo steps kept.
pub const HISTORY_LIMIT: usize = 200;
/// Drags shorter than this (× unit) make no shape.
const MIN_DRAG: f64 = 4.0;
/// Freehand points closer than this (× unit) to the last one are skipped.
const MIN_FREEHAND_STEP: f64 = 1.5;
/// Hit-test slack around a shape's bounds (× unit).
const HIT_PAD: f64 = 6.0;
/// Radius of a drawn handle (× unit).
const HANDLE_RADIUS: f64 = 4.5;
/// How close a press must be to a handle to grab it (× unit).
const HANDLE_HIT: f64 = 9.0;

/// The tool, colour and stroke new shapes get.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Style {
    pub tool: Tool,
    pub colour: Rgba,
    pub size: f64,
}

impl Default for Style {
    /// The settings' defaults.
    fn default() -> Self {
        let d = AnnotationDefaults::default();
        Self {
            tool: d.tool.into(),
            colour: Rgba::parse_hex(&d.colour).expect("default colour is #rrggbb"),
            size: d.stroke.width() as f64,
        }
    }
}

/// Text being typed. It is not a shape until committed; the UI shows its own editor.
#[derive(Debug, Clone, PartialEq)]
pub struct TextDraft {
    pub at: Pt,
    pub colour: Rgba,
    pub size: f64,
    pub unit: f64,
    pub text: String,
}

impl TextDraft {
    pub fn font_px(&self) -> f64 {
        crate::shape::font_px(self.size, self.unit)
    }
}

#[derive(Debug, Clone, Copy, PartialEq)]
pub struct DrawOptions {
    /// Clip shapes to this rectangle (the capture tool's selection).
    pub clip: Option<RectF>,
    /// For export: no selection outline, no crop overlay.
    pub clean: bool,
}

#[derive(Clone)]
struct Snapshot {
    shapes: Vec<Shape>,
    base: Option<Frame>,
}

#[derive(Debug, Clone, Copy)]
struct Moving {
    last: Pt,
    moved: bool,
}

/// A handle of the selected shape being dragged.
#[derive(Debug, Clone)]
struct Reshaping {
    handle: Handle,
    /// The shape before the drag: every motion reshapes it afresh.
    from: Shape,
    moved: bool,
}

pub struct Annotator {
    tool: Tool,
    colour: Rgba,
    size: f64,
    unit: f64,
    allowed: Vec<Tool>,
    base: Option<Frame>,
    shapes: Vec<Shape>,
    past: Vec<Snapshot>,
    future: Vec<Snapshot>,
    draft: Option<Shape>,
    selected: Option<usize>,
    moving: Option<Moving>,
    reshaping: Option<Reshaping>,
    crop_drag: Option<(Pt, Pt)>,
    pending_crop: Option<RectF>,
    text: Option<TextDraft>,
    /// Whether Shift was held at the last motion, for the release point.
    shift: bool,
    measure: Box<dyn TextMeasure>,
}

impl Annotator {
    /// `unit` scales strokes and text to the image; `allowed` are the tools offered.
    pub fn new(style: Style, unit: f64, base: Option<Frame>, allowed: &[Tool]) -> Self {
        let allowed = allowed.to_vec();
        let tool = if allowed.contains(&style.tool) {
            style.tool
        } else {
            allowed.first().copied().unwrap_or(Tool::Select)
        };
        Self {
            tool,
            colour: style.colour,
            size: style.size,
            unit: if unit > 0.0 { unit } else { 1.0 },
            allowed,
            base,
            shapes: Vec::new(),
            past: Vec::new(),
            future: Vec::new(),
            draft: None,
            selected: None,
            moving: None,
            reshaping: None,
            crop_drag: None,
            pending_crop: None,
            text: None,
            shift: false,
            measure: Box::new(ApproxMeasure),
        }
    }

    /// Measure text with real font metrics.
    pub fn with_measure(mut self, measure: Box<dyn TextMeasure>) -> Self {
        self.measure = measure;
        self
    }

    // ----- state ------------------------------------------------------------------------

    pub fn tool(&self) -> Tool {
        self.tool
    }
    pub fn colour(&self) -> Rgba {
        self.colour
    }
    pub fn size(&self) -> f64 {
        self.size
    }
    pub fn unit(&self) -> f64 {
        self.unit
    }
    pub fn style(&self) -> Style {
        Style {
            tool: self.tool,
            colour: self.colour,
            size: self.size,
        }
    }
    pub fn allowed(&self) -> &[Tool] {
        &self.allowed
    }
    pub fn base(&self) -> Option<&Frame> {
        self.base.as_ref()
    }
    pub fn shapes(&self) -> &[Shape] {
        &self.shapes
    }
    pub fn draft(&self) -> Option<&Shape> {
        self.draft.as_ref()
    }
    pub fn selected(&self) -> Option<&Shape> {
        self.selected.and_then(|i| self.shapes.get(i))
    }
    pub fn text_draft(&self) -> Option<&TextDraft> {
        self.text.as_ref()
    }
    pub fn pending_crop(&self) -> Option<RectF> {
        self.pending_crop
    }
    pub fn can_undo(&self) -> bool {
        !self.past.is_empty()
    }
    pub fn can_redo(&self) -> bool {
        !self.future.is_empty()
    }
    /// A pointer drag is in progress (drawing, moving or reshaping a shape, or cropping).
    pub fn is_dragging(&self) -> bool {
        self.draft.is_some()
            || self.moving.is_some()
            || self.reshaping.is_some()
            || self.crop_drag.is_some()
    }

    /// Pick a tool. Commits typed text and drops the selection. False if not offered.
    pub fn set_tool(&mut self, t: Tool) -> bool {
        if !self.allowed.contains(&t) {
            return false;
        }
        self.commit_text();
        self.tool = t;
        self.selected = None;
        if t != Tool::Crop {
            self.pending_crop = None;
        }
        true
    }

    /// The tool for a key press (no modifiers, not while typing). True if it was a tool key.
    pub fn key(&mut self, c: char) -> bool {
        Tool::from_key(c).is_some_and(|t| self.set_tool(t))
    }

    /// New colour; also recolours the selected shape (undoable).
    pub fn set_colour(&mut self, c: Rgba) {
        self.colour = c;
        if let Some(i) = self.selected
            && self.shapes[i].colour != c
        {
            self.snapshot();
            self.shapes[i].colour = c;
        }
        if let Some(t) = &mut self.text {
            t.colour = c;
        }
    }

    /// New stroke size; also applies to the selected shape (undoable).
    pub fn set_size(&mut self, s: f64) {
        self.size = s;
        if let Some(i) = self.selected
            && self.shapes[i].size != s
        {
            self.snapshot();
            self.shapes[i].size = s;
        }
        if let Some(t) = &mut self.text {
            t.size = s;
        }
    }

    fn current(&self) -> Snapshot {
        Snapshot {
            shapes: self.shapes.clone(),
            base: self.base.clone(),
        }
    }

    /// Record the state before a change.
    fn snapshot(&mut self) {
        self.past.push(self.current());
        if self.past.len() > HISTORY_LIMIT {
            self.past.remove(0);
        }
        self.future.clear();
    }

    fn restore(&mut self, s: Snapshot) {
        self.shapes = s.shapes;
        self.base = s.base;
        self.selected = None;
    }

    pub fn undo(&mut self) -> bool {
        self.commit_text();
        let Some(prev) = self.past.pop() else {
            return false;
        };
        self.future.push(self.current());
        self.restore(prev);
        true
    }

    pub fn redo(&mut self) -> bool {
        let Some(next) = self.future.pop() else {
            return false;
        };
        self.past.push(self.current());
        self.restore(next);
        true
    }

    /// Drop every shape and the history (a new image). Style stays.
    pub fn reset(&mut self, base: Option<Frame>) {
        self.base = base;
        self.shapes.clear();
        self.past.clear();
        self.future.clear();
        self.draft = None;
        self.selected = None;
        self.moving = None;
        self.reshaping = None;
        self.crop_drag = None;
        self.pending_crop = None;
        self.text = None;
    }

    pub fn deselect(&mut self) -> bool {
        self.selected.take().is_some()
    }

    pub fn delete_selected(&mut self) -> bool {
        let Some(i) = self.selected else { return false };
        self.snapshot();
        self.shapes.remove(i);
        self.selected = None;
        true
    }

    /// The step number the next step counter gets: highest so far + 1.
    pub fn next_step(&self) -> u32 {
        1 + self
            .shapes
            .iter()
            .filter(|s| s.kind == ShapeKind::Step)
            .map(|s| s.number)
            .max()
            .unwrap_or(0)
    }

    /// The topmost shape at `p`.
    pub fn hit(&self, p: Pt) -> Option<usize> {
        let pad = HIT_PAD * self.unit;
        self.shapes
            .iter()
            .rposition(|s| s.bbox(self.measure.as_ref()).contains(p, pad))
    }

    pub fn bbox(&self, s: &Shape) -> RectF {
        s.bbox(self.measure.as_ref())
    }

    /// The handle of the selected shape at `p` (Select tool only).
    pub fn handle_at(&self, p: Pt) -> Option<Handle> {
        if self.tool != Tool::Select {
            return None;
        }
        let reach = HANDLE_HIT * self.unit;
        let handles = self.selected()?.handles();
        // The nearest within reach; on a tie the earlier (an end or a corner) wins.
        handles
            .iter()
            .map(|&(h, at)| (h, at.dist(p)))
            .filter(|&(_, d)| d <= reach)
            .fold(None, |best: Option<(Handle, f64)>, (h, d)| match best {
                Some((_, bd)) if bd <= d => best,
                _ => Some((h, d)),
            })
            .map(|(h, _)| h)
    }

    /// The pointer shape over `p` with the Select tool: a handle's own cursor, or Move
    /// over a shape. `None` elsewhere, and for other tools.
    pub fn select_cursor(&self, p: Pt) -> Option<CursorHint> {
        if self.tool != Tool::Select {
            return None;
        }
        if let Some(r) = &self.reshaping {
            return Some(r.handle.cursor());
        }
        if self.moving.is_some() {
            return Some(CursorHint::Move);
        }
        if let Some(h) = self.handle_at(p) {
            return Some(h.cursor());
        }
        self.hit(p).map(|_| CursorHint::Move)
    }

    // ----- pointer ----------------------------------------------------------------------

    /// Button pressed at `p`. Returns false if the press did nothing.
    pub fn press(&mut self, p: Pt) -> bool {
        if self.text.is_some() {
            // A click elsewhere finishes the text being typed.
            self.commit_text();
            return true;
        }
        match self.tool {
            Tool::Text => {
                self.selected = None;
                self.text = Some(TextDraft {
                    at: p,
                    colour: self.colour,
                    size: self.size,
                    unit: self.unit,
                    text: String::new(),
                });
            }
            Tool::Step => {
                self.snapshot();
                let mut s = self.new_shape(ShapeKind::Step, vec![p]);
                s.number = self.next_step();
                self.shapes.push(s);
            }
            Tool::Select => {
                if let (Some(handle), Some(i)) = (self.handle_at(p), self.selected) {
                    self.reshaping = Some(Reshaping {
                        handle,
                        from: self.shapes[i].clone(),
                        moved: false,
                    });
                    return true;
                }
                self.selected = self.hit(p);
                match self.selected {
                    Some(i) => {
                        self.colour = self.shapes[i].colour;
                        self.size = self.shapes[i].size;
                        self.moving = Some(Moving {
                            last: p,
                            moved: false,
                        });
                    }
                    None => self.moving = None,
                }
            }
            Tool::Crop => {
                self.pending_crop = None;
                self.crop_drag = Some((p, p));
            }
            t => {
                let kind = t.shape_kind().expect("drawing tool");
                let points = if kind.is_freehand() {
                    vec![p]
                } else {
                    vec![p, p]
                };
                self.draft = Some(self.new_shape(kind, points));
            }
        }
        true
    }

    /// Pointer moved to `p` with the button held. `shift` snaps lines to 45° and makes
    /// rectangles and ellipses square; on a bend handle it keeps the curve symmetric.
    pub fn motion(&mut self, p: Pt, shift: bool) {
        self.shift = shift;
        if let Some(r) = &mut self.reshaping {
            let first = !r.moved;
            r.moved = true;
            let shape = r.from.with_handle(r.handle, p, shift);
            if first {
                self.snapshot();
            }
            if let Some(i) = self.selected {
                self.shapes[i] = shape;
            }
            return;
        }
        if let Some(m) = &mut self.moving {
            let (dx, dy) = (p.x - m.last.x, p.y - m.last.y);
            m.last = p;
            let first = !m.moved;
            m.moved = true;
            if first {
                self.snapshot();
            }
            if let Some(i) = self.selected {
                self.shapes[i].translate(dx, dy);
            }
            return;
        }
        if let Some((a, _)) = self.crop_drag {
            self.crop_drag = Some((a, p));
            return;
        }
        let unit = self.unit;
        let Some(d) = &mut self.draft else { return };
        if d.kind.is_freehand() {
            let last = *d.points.last().expect("freehand has a point");
            if p.dist(last) > MIN_FREEHAND_STEP * unit {
                d.points.push(p);
            }
            return;
        }
        let a = d.points[0];
        let p = if shift { constrain(d.kind, a, p) } else { p };
        d.points[1] = p;
    }

    /// Button released at `p`. A drag first follows the pointer there: the last motion
    /// events can arrive merged into the release.
    pub fn release_at(&mut self, p: Pt) {
        if self.is_dragging() {
            self.motion(p, self.shift);
        }
        self.release();
    }

    pub fn release(&mut self) {
        if self.moving.take().is_some() || self.reshaping.take().is_some() {
            return;
        }
        let min = MIN_DRAG * self.unit;
        if let Some((a, b)) = self.crop_drag.take() {
            if a.dist(b) >= min {
                self.pending_crop = Some(RectF::from_corners(a, b));
            }
            return;
        }
        let Some(d) = self.draft.take() else { return };
        let tiny = if d.kind.is_freehand() {
            d.points.len() < 2
        } else {
            d.points[0].dist(d.points[1]) < min
        };
        if !tiny {
            self.snapshot();
            self.shapes.push(d);
        }
    }

    fn new_shape(&self, kind: ShapeKind, points: Vec<Pt>) -> Shape {
        Shape::new(kind, self.colour, self.size, self.unit, points)
    }

    // ----- text -------------------------------------------------------------------------

    /// The text being typed changed.
    pub fn set_text(&mut self, text: &str) {
        if let Some(t) = &mut self.text {
            t.text = text.to_owned();
        }
    }

    /// Finish typing (`Enter`, a click elsewhere, a tool change). Empty text adds nothing.
    /// True if a shape was added.
    pub fn commit_text(&mut self) -> bool {
        let Some(t) = self.text.take() else {
            return false;
        };
        let text = t.text.trim_end();
        if text.is_empty() {
            return false;
        }
        self.snapshot();
        let mut s = Shape::new(ShapeKind::Text, t.colour, t.size, t.unit, vec![t.at]);
        s.text = text.to_owned();
        self.shapes.push(s);
        true
    }

    /// `Esc` while typing.
    pub fn cancel_text(&mut self) -> bool {
        self.text.take().is_some()
    }

    // ----- crop (editor) ----------------------------------------------------------------

    pub fn cancel_crop(&mut self) -> bool {
        self.crop_drag = None;
        self.pending_crop.take().is_some()
    }

    /// Crop the base image to the pending crop and move the shapes to match. Undoable.
    /// Switches back to the Arrow tool. Returns the new size.
    pub fn apply_crop(&mut self) -> Option<PxSize> {
        let pending = self.pending_crop?;
        let base = self.base.as_ref()?;
        let bounds = PxRect::new(0, 0, base.width(), base.height());
        let r = pending.to_px_rounded().intersect(&bounds)?;
        let cropped = base.crop(r)?;
        self.snapshot();
        self.base = Some(cropped);
        for s in &mut self.shapes {
            s.translate(-r.x as f64, -r.y as f64);
        }
        self.pending_crop = None;
        self.set_tool(Tool::Arrow);
        Some(r.size())
    }

    // ----- drawing ----------------------------------------------------------------------

    pub fn draw(&self, p: &mut dyn Painter, opts: &DrawOptions) {
        let base = self.base.as_ref();
        p.save();
        if let Some(c) = opts.clip {
            p.clip(c);
        }
        for s in &self.shapes {
            s.draw(p, base);
        }
        if let Some(d) = &self.draft {
            d.draw(p, base);
        }
        p.restore();

        // Outside the clip: handles on the edge of the capture region stay whole.
        if !opts.clean
            && let Some(s) = self.selected()
        {
            self.draw_selection(p, s);
        }

        if !opts.clean {
            let crop = self
                .crop_drag
                .map(|(a, b)| RectF::from_corners(a, b))
                .or(self.pending_crop);
            if let Some(c) = crop {
                self.draw_crop(p, c);
            }
        }
    }

    /// The selection: a dashed outline (except on lines, whose handles show them), then
    /// the handles. The bend handle is filled in the accent colour to tell it apart.
    fn draw_selection(&self, p: &mut dyn Painter, s: &Shape) {
        let u = self.unit;
        if !s.can_bend() {
            let b = self.bbox(s).inflate(5.0 * u);
            let pen = Pen::new(Rgba::ACCENT_2, 1.5 * u).dash(5.0 * u, 4.0 * u);
            p.stroke(&Path::rect(b), &pen);
        }
        if self.tool != Tool::Select {
            return;
        }
        for (h, at) in s.handles() {
            let dot = Path::circle(at, HANDLE_RADIUS * u);
            let (fill, ring) = if h == Handle::Bend {
                (Rgba::ACCENT_2, Rgba::WHITE)
            } else {
                (Rgba::WHITE, Rgba::ACCENT_2)
            };
            p.fill(&dot, fill);
            p.stroke(&dot, &Pen::new(ring, 1.5 * u));
        }
    }

    fn draw_crop(&self, p: &mut dyn Painter, c: RectF) {
        let u = self.unit;
        let outer = self
            .base
            .as_ref()
            .map(|b| RectF::new(0.0, 0.0, b.width() as f64, b.height() as f64))
            .unwrap_or_else(|| c.inflate(10_000.0));
        let mut dim = Path::rect(outer);
        dim.extend(&Path::rect(c));
        p.fill(&dim, Rgba::shadow(0.58));

        let thirds = Pen::new(Rgba::WHITE.fade(0.3), u);
        for i in 1..3 {
            let f = i as f64 / 3.0;
            let x = c.x + c.w * f;
            let y = c.y + c.h * f;
            p.stroke(
                &Path::line(Pt::new(x, c.y), Pt::new(x, c.bottom())),
                &thirds,
            );
            p.stroke(&Path::line(Pt::new(c.x, y), Pt::new(c.right(), y)), &thirds);
        }
        p.stroke(&Path::rect(c), &Pen::new(Rgba::WHITE, 2.0 * u));

        let l = (18.0 * u).min(c.w / 3.0).min(c.h / 3.0);
        let corners = [
            (c.x, c.y, 1.0, 1.0),
            (c.right(), c.y, -1.0, 1.0),
            (c.x, c.bottom(), 1.0, -1.0),
            (c.right(), c.bottom(), -1.0, -1.0),
        ];
        let bracket = Pen::new(Rgba::WHITE, 4.0 * u).cap(crate::painter::Cap::Butt);
        for (x, y, sx, sy) in corners {
            let mut path = Path::new();
            path.move_to(Pt::new(x, y + l * sy))
                .line_to(Pt::new(x, y))
                .line_to(Pt::new(x + l * sx, y));
            p.stroke(&path, &bracket);
        }
    }
}

/// `Shift` while drawing: lines and arrows snap to 45°, boxes become squares.
fn constrain(kind: ShapeKind, a: Pt, p: Pt) -> Pt {
    match kind {
        ShapeKind::Line | ShapeKind::Arrow => snap_45(a, p),
        _ => square_from(a, p),
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::painter::{DisplayList, Op};

    fn ann() -> Annotator {
        Annotator::new(Style::default(), 1.0, None, &Tool::CAPTURE)
    }

    fn pt(x: f64, y: f64) -> Pt {
        Pt::new(x, y)
    }

    fn drag(a: &mut Annotator, from: Pt, to: Pt) {
        a.press(from);
        a.motion(to, false);
        a.release();
    }

    #[test]
    fn drawing_adds_a_shape_with_current_style() {
        let mut a = ann();
        a.set_tool(Tool::Rect);
        a.set_colour(Rgba::rgb(1, 2, 3));
        a.set_size(8.0);
        drag(&mut a, pt(10.0, 10.0), pt(50.0, 40.0));
        assert_eq!(a.shapes().len(), 1);
        let s = &a.shapes()[0];
        assert_eq!(s.kind, ShapeKind::Rect);
        assert_eq!(s.colour, Rgba::rgb(1, 2, 3));
        assert_eq!(s.size, 8.0);
        assert!(a.can_undo());
    }

    #[test]
    fn tiny_drags_are_ignored() {
        let mut a = ann();
        drag(&mut a, pt(10.0, 10.0), pt(12.0, 11.0));
        assert!(a.shapes().is_empty());
        assert!(!a.can_undo());
        a.set_tool(Tool::Pen);
        a.press(pt(5.0, 5.0));
        a.release();
        assert!(a.shapes().is_empty(), "a pen click has one point");
    }

    #[test]
    fn tiny_threshold_scales_with_unit() {
        let mut a = Annotator::new(Style::default(), 2.0, None, &Tool::CAPTURE);
        drag(&mut a, pt(0.0, 0.0), pt(6.0, 0.0));
        assert!(a.shapes().is_empty());
        drag(&mut a, pt(0.0, 0.0), pt(9.0, 0.0));
        assert_eq!(a.shapes().len(), 1);
    }

    #[test]
    fn freehand_skips_close_points() {
        let mut a = ann();
        a.set_tool(Tool::Pen);
        a.press(pt(0.0, 0.0));
        a.motion(pt(1.0, 0.0), false);
        a.motion(pt(2.0, 0.0), false);
        a.motion(pt(10.0, 0.0), false);
        a.release();
        assert_eq!(a.shapes()[0].points.len(), 3);
    }

    #[test]
    fn shift_snaps_lines_to_45_degrees() {
        let mut a = ann();
        a.set_tool(Tool::Line);
        a.press(pt(0.0, 0.0));
        a.motion(pt(100.0, 10.0), true);
        a.release();
        let b = a.shapes()[0].points[1];
        assert!(b.y.abs() < 1e-9);
        assert!((b.x - 100.0f64.hypot(10.0)).abs() < 1e-9);

        a.press(pt(0.0, 0.0));
        a.motion(pt(50.0, -45.0), true);
        a.release();
        let b = a.shapes()[1].points[1];
        assert!((b.x + b.y).abs() < 1e-9, "snapped to the 45° diagonal");
    }

    #[test]
    fn shift_makes_squares_in_any_direction() {
        let mut a = ann();
        a.set_tool(Tool::Ellipse);
        a.press(pt(100.0, 100.0));
        a.motion(pt(80.0, 150.0), true);
        a.release();
        assert_eq!(a.shapes()[0].points[1], pt(50.0, 150.0));
    }

    #[test]
    fn step_numbers_continue_from_highest() {
        let mut a = ann();
        a.set_tool(Tool::Step);
        a.press(pt(10.0, 10.0));
        a.press(pt(100.0, 10.0));
        a.press(pt(200.0, 10.0));
        let nums: Vec<u32> = a.shapes().iter().map(|s| s.number).collect();
        assert_eq!(nums, [1, 2, 3]);
        // Delete step 1: the next is still 4.
        a.set_tool(Tool::Select);
        a.press(pt(10.0, 10.0));
        a.release();
        assert!(a.delete_selected());
        a.set_tool(Tool::Step);
        a.press(pt(300.0, 10.0));
        assert_eq!(a.shapes().last().unwrap().number, 4);
    }

    #[test]
    fn select_moves_shape_and_undo_restores() {
        let mut a = ann();
        a.set_tool(Tool::Line);
        a.set_colour(Rgba::rgb(9, 9, 9));
        drag(&mut a, pt(10.0, 10.0), pt(50.0, 10.0));
        a.set_tool(Tool::Select);
        a.set_colour(Rgba::WHITE);
        a.press(pt(30.0, 10.0));
        assert!(a.selected().is_some());
        assert_eq!(a.colour(), Rgba::rgb(9, 9, 9), "selection adopts its style");
        a.motion(pt(40.0, 30.0), false);
        a.motion(pt(50.0, 50.0), false);
        a.release();
        assert_eq!(a.shapes()[0].points[0], pt(30.0, 50.0));
        assert!(a.undo());
        assert_eq!(a.shapes()[0].points[0], pt(10.0, 10.0), "one undo per move");
        assert!(a.redo());
        assert_eq!(a.shapes()[0].points[0], pt(30.0, 50.0));
    }

    #[test]
    fn clicking_without_moving_adds_no_history() {
        let mut a = ann();
        drag(&mut a, pt(10.0, 10.0), pt(50.0, 10.0));
        a.set_tool(Tool::Select);
        a.press(pt(30.0, 10.0));
        a.release();
        a.undo();
        assert!(a.shapes().is_empty(), "the only undo step was the draw");
    }

    #[test]
    fn restyling_selection_is_undoable() {
        let mut a = ann();
        drag(&mut a, pt(10.0, 10.0), pt(50.0, 10.0));
        a.set_tool(Tool::Select);
        a.press(pt(30.0, 10.0));
        a.release();
        a.set_colour(Rgba::rgb(0, 0, 255));
        a.set_size(8.0);
        assert_eq!(a.shapes()[0].colour, Rgba::rgb(0, 0, 255));
        assert_eq!(a.shapes()[0].size, 8.0);
        a.undo();
        a.undo();
        assert_eq!(a.shapes()[0].colour, Style::default().colour);
    }

    #[test]
    fn hit_prefers_topmost() {
        let mut a = ann();
        a.set_tool(Tool::Rect);
        drag(&mut a, pt(0.0, 0.0), pt(100.0, 100.0));
        drag(&mut a, pt(20.0, 20.0), pt(60.0, 60.0));
        assert_eq!(a.hit(pt(40.0, 40.0)), Some(1));
        assert_eq!(a.hit(pt(90.0, 90.0)), Some(0));
        assert_eq!(a.hit(pt(300.0, 300.0)), None);
    }

    #[test]
    fn new_change_clears_redo() {
        let mut a = ann();
        drag(&mut a, pt(0.0, 0.0), pt(50.0, 0.0));
        a.undo();
        assert!(a.can_redo());
        drag(&mut a, pt(0.0, 0.0), pt(0.0, 50.0));
        assert!(!a.can_redo());
    }

    #[test]
    fn history_is_capped() {
        let mut a = ann();
        a.set_tool(Tool::Step);
        for i in 0..HISTORY_LIMIT + 10 {
            a.press(pt(i as f64, 0.0));
        }
        let mut undos = 0;
        while a.undo() {
            undos += 1;
        }
        assert_eq!(undos, HISTORY_LIMIT);
    }

    #[test]
    fn text_commits_trimmed_and_skips_empty() {
        let mut a = ann();
        a.set_tool(Tool::Text);
        a.press(pt(10.0, 10.0));
        assert!(a.text_draft().is_some());
        a.set_text("   \n ");
        assert!(!a.commit_text());
        assert!(a.shapes().is_empty());

        a.press(pt(10.0, 10.0));
        a.set_text("Hello\nworld \n");
        // A click elsewhere commits instead of starting another text.
        assert!(a.press(pt(200.0, 200.0)));
        assert!(a.text_draft().is_none());
        assert_eq!(a.shapes()[0].text, "Hello\nworld");
    }

    #[test]
    fn cancel_text_adds_nothing() {
        let mut a = ann();
        a.set_tool(Tool::Text);
        a.press(pt(10.0, 10.0));
        a.set_text("hi");
        assert!(a.cancel_text());
        assert!(a.shapes().is_empty());
    }

    #[test]
    fn tool_change_commits_text() {
        let mut a = ann();
        a.set_tool(Tool::Text);
        a.press(pt(10.0, 10.0));
        a.set_text("note");
        a.set_tool(Tool::Arrow);
        assert_eq!(a.shapes().len(), 1);
    }

    #[test]
    fn tool_keys_respect_allowed_tools() {
        let mut a = ann();
        assert!(a.key('P'));
        assert_eq!(a.tool(), Tool::Pen);
        assert!(!a.key('c'), "no crop in the capture tool");
        assert_eq!(a.tool(), Tool::Pen);
        assert!(!a.key('z'));
    }

    #[test]
    fn starting_tool_falls_back_when_not_allowed() {
        let style = Style {
            tool: Tool::Crop,
            ..Style::default()
        };
        let a = Annotator::new(style, 1.0, None, &Tool::CAPTURE);
        assert_eq!(a.tool(), Tool::Select);
    }

    #[test]
    fn crop_moves_shapes_and_undoes() {
        let base = Frame::filled(PxSize::new(200, 100), [0, 0, 0, 255]);
        let mut a = Annotator::new(Style::default(), 1.0, Some(base), &Tool::ALL);
        drag(&mut a, pt(60.0, 40.0), pt(100.0, 40.0));
        a.set_tool(Tool::Crop);
        drag(&mut a, pt(50.0, 20.0), pt(150.0, 80.0));
        assert_eq!(a.pending_crop(), Some(RectF::new(50.0, 20.0, 100.0, 60.0)));
        assert_eq!(a.apply_crop(), Some(PxSize::new(100, 60)));
        assert_eq!(a.base().unwrap().size(), PxSize::new(100, 60));
        assert_eq!(a.shapes()[0].points[0], pt(10.0, 20.0));
        assert_eq!(a.tool(), Tool::Arrow);
        a.undo();
        assert_eq!(a.base().unwrap().size(), PxSize::new(200, 100));
        assert_eq!(a.shapes()[0].points[0], pt(60.0, 40.0));
    }

    fn screen(a: &Annotator, clean: bool) -> DisplayList {
        let mut dl = DisplayList::new();
        a.draw(&mut dl, &DrawOptions { clip: None, clean });
        dl
    }

    fn dashed(dl: &DisplayList) -> bool {
        dl.ops
            .iter()
            .any(|o| matches!(o, Op::Stroke(_, pen) if pen.dash.is_some()))
    }

    /// Handles are white or accent dots; no shape here is drawn in those colours.
    fn handle_dots(dl: &DisplayList) -> usize {
        dl.ops
            .iter()
            .filter(|o| matches!(o, Op::Fill(_, c) if *c == Rgba::WHITE || *c == Rgba::ACCENT_2))
            .count()
    }

    /// Draw a shape with `tool`, then select it.
    fn drawn_and_selected(tool: Tool, from: Pt, to: Pt) -> Annotator {
        let mut a = ann();
        a.set_tool(tool);
        drag(&mut a, from, to);
        a.set_tool(Tool::Select);
        a.press(from.mid(to));
        a.release();
        assert!(a.selected().is_some());
        a
    }

    #[test]
    fn clean_draw_has_no_selection_marks() {
        let a = drawn_and_selected(Tool::Rect, pt(10.0, 10.0), pt(50.0, 40.0));
        let on_screen = screen(&a, false);
        assert!(dashed(&on_screen));
        assert_eq!(handle_dots(&on_screen), 8, "four corners and four edges");
        let export = screen(&a, true);
        assert!(!dashed(&export));
        assert_eq!(handle_dots(&export), 0);
    }

    #[test]
    fn selected_line_shows_ends_and_bend_without_outline() {
        let a = drawn_and_selected(Tool::Line, pt(10.0, 10.0), pt(90.0, 10.0));
        let on_screen = screen(&a, false);
        assert!(!dashed(&on_screen));
        assert_eq!(handle_dots(&on_screen), 3);
    }

    #[test]
    fn handles_only_with_select_tool_and_a_selection() {
        let mut a = ann();
        a.set_tool(Tool::Line);
        drag(&mut a, pt(10.0, 10.0), pt(90.0, 10.0));
        assert_eq!(a.handle_at(pt(90.0, 10.0)), None, "nothing selected");
        a.set_tool(Tool::Select);
        a.press(pt(50.0, 10.0));
        a.release();
        assert_eq!(a.handle_at(pt(92.0, 12.0)), Some(Handle::End));
        assert_eq!(a.handle_at(pt(10.0, 10.0)), Some(Handle::Start));
        assert_eq!(a.handle_at(pt(50.0, 14.0)), Some(Handle::Bend));
        assert_eq!(a.handle_at(pt(30.0, 10.0)), None);
        assert_eq!(a.select_cursor(pt(90.0, 10.0)), Some(CursorHint::Crosshair));
        assert_eq!(a.select_cursor(pt(30.0, 10.0)), Some(CursorHint::Move));
    }

    #[test]
    fn dragging_an_end_moves_only_that_end_and_undoes_once() {
        let mut a = drawn_and_selected(Tool::Arrow, pt(10.0, 10.0), pt(90.0, 10.0));
        a.press(pt(90.0, 10.0));
        a.motion(pt(100.0, 40.0), false);
        a.motion(pt(120.0, 60.0), false);
        a.release();
        assert_eq!(a.shapes()[0].points, vec![pt(10.0, 10.0), pt(120.0, 60.0)]);
        assert!(a.selected().is_some(), "still selected after reshaping");
        a.undo();
        assert_eq!(a.shapes()[0].points, vec![pt(10.0, 10.0), pt(90.0, 10.0)]);
    }

    #[test]
    fn shift_snaps_a_dragged_end_to_45_degrees() {
        let mut a = drawn_and_selected(Tool::Line, pt(0.0, 0.0), pt(100.0, 0.0));
        a.press(pt(100.0, 0.0));
        a.motion(pt(100.0, 90.0), true);
        a.release();
        let b = a.shapes()[0].points[1];
        assert!((b.x - b.y).abs() < 1e-9, "on the diagonal: {b:?}");
    }

    #[test]
    fn dragging_the_middle_curves_a_line() {
        let mut a = drawn_and_selected(Tool::Arrow, pt(0.0, 100.0), pt(200.0, 100.0));
        a.press(pt(100.0, 100.0));
        a.motion(pt(100.0, 40.0), false);
        a.release();
        let s = &a.shapes()[0];
        assert_eq!(s.bend(), Some(pt(100.0, 40.0)));
        // The curve passes through the bend, so the bounds reach it.
        assert!(a.bbox(s).y <= 40.0);
        // Drawn as a quadratic curve.
        let curved = screen(&a, true)
            .ops
            .iter()
            .any(|o| matches!(o, Op::Stroke(path, _) if path.els.iter().any(|e| matches!(e, crate::path::El::Quad(..)))));
        assert!(curved);
        // The handle follows the bend, and the shape can still be hit there.
        assert_eq!(a.handle_at(pt(100.0, 40.0)), Some(Handle::Bend));
        a.undo();
        assert_eq!(a.shapes()[0].bend(), None);
    }

    #[test]
    fn a_bend_dragged_back_to_the_middle_straightens() {
        let mut a = drawn_and_selected(Tool::Line, pt(0.0, 0.0), pt(100.0, 0.0));
        a.press(pt(50.0, 0.0));
        a.motion(pt(50.0, 30.0), false);
        a.motion(pt(51.0, 2.0), false);
        a.release();
        assert_eq!(a.shapes()[0].bend(), None);
        assert_eq!(a.shapes()[0].points.len(), 2);
    }

    #[test]
    fn shift_keeps_a_bend_symmetric() {
        let mut a = drawn_and_selected(Tool::Line, pt(0.0, 0.0), pt(100.0, 0.0));
        a.press(pt(50.0, 0.0));
        a.motion(pt(80.0, 30.0), true);
        a.release();
        assert_eq!(a.shapes()[0].bend(), Some(pt(50.0, 30.0)));
    }

    #[test]
    fn moving_an_end_keeps_the_bend_relative_to_the_line() {
        let mut a = drawn_and_selected(Tool::Line, pt(0.0, 0.0), pt(100.0, 0.0));
        a.press(pt(50.0, 0.0));
        a.motion(pt(50.0, -30.0), false);
        a.release();
        a.press(pt(100.0, 0.0));
        a.motion(pt(100.0, 40.0), false);
        a.release();
        assert_eq!(a.shapes()[0].bend(), Some(pt(50.0, -10.0)));
    }

    #[test]
    fn moving_and_cropping_carry_the_bend() {
        let mut a = drawn_and_selected(Tool::Line, pt(0.0, 0.0), pt(100.0, 0.0));
        a.press(pt(50.0, 0.0));
        a.motion(pt(50.0, 30.0), false);
        a.release();
        a.press(pt(20.0, 3.0));
        a.motion(pt(30.0, 13.0), false);
        a.release();
        assert_eq!(a.shapes()[0].bend(), Some(pt(60.0, 40.0)));
    }

    #[test]
    fn box_corners_and_edges_resize_and_flip() {
        let mut a = drawn_and_selected(Tool::Ellipse, pt(10.0, 10.0), pt(50.0, 40.0));
        // South-east corner out.
        a.press(pt(50.0, 40.0));
        a.motion(pt(70.0, 60.0), false);
        a.release();
        assert_eq!(a.shapes()[0].points, vec![pt(10.0, 10.0), pt(70.0, 60.0)]);
        // West edge: only x changes.
        a.press(pt(10.0, 35.0));
        a.motion(pt(20.0, 0.0), false);
        a.release();
        assert_eq!(a.shapes()[0].points, vec![pt(20.0, 10.0), pt(70.0, 60.0)]);
        // North edge dragged past the bottom flips the box.
        a.press(pt(45.0, 10.0));
        a.motion(pt(45.0, 80.0), false);
        a.release();
        assert_eq!(a.shapes()[0].points, vec![pt(20.0, 60.0), pt(70.0, 80.0)]);
        assert_eq!(
            a.select_cursor(pt(20.0, 60.0)),
            Some(CursorHint::ResizeDiagonalDown)
        );
    }

    #[test]
    fn shift_keeps_a_box_square_from_its_corner() {
        let mut a = drawn_and_selected(Tool::Rect, pt(0.0, 0.0), pt(40.0, 40.0));
        a.press(pt(40.0, 40.0));
        a.motion(pt(100.0, 60.0), true);
        a.release();
        assert_eq!(a.shapes()[0].points, vec![pt(0.0, 0.0), pt(100.0, 100.0)]);
    }

    #[test]
    fn release_point_finishes_the_drag() {
        let mut a = drawn_and_selected(Tool::Line, pt(0.0, 0.0), pt(100.0, 0.0));
        a.press(pt(100.0, 0.0));
        a.motion(pt(100.0, 50.0), true);
        // The last motion arrived merged into the release.
        a.release_at(pt(100.0, 90.0));
        let b = a.shapes()[0].points[1];
        assert!((b.x - b.y).abs() < 1e-9, "still snapped with Shift: {b:?}");
        assert!(b.y > 60.0);
        assert!(!a.is_dragging());
        // A release without a drag changes nothing.
        a.release_at(pt(5.0, 5.0));
        assert_eq!(a.shapes()[0].points[1], b);
    }

    #[test]
    fn text_and_steps_have_no_handles() {
        let mut a = ann();
        a.set_tool(Tool::Step);
        a.press(pt(50.0, 50.0));
        a.set_tool(Tool::Select);
        a.press(pt(50.0, 50.0));
        a.release();
        assert!(a.selected().is_some());
        assert_eq!(a.handle_at(pt(50.0, 50.0)), None);
    }

    #[test]
    fn draw_clips_and_balances_save_restore() {
        let mut a = ann();
        drag(&mut a, pt(10.0, 10.0), pt(50.0, 10.0));
        let clip = RectF::new(0.0, 0.0, 20.0, 20.0);
        let mut dl = DisplayList::new();
        a.draw(
            &mut dl,
            &DrawOptions {
                clip: Some(clip),
                clean: true,
            },
        );
        assert!(matches!(dl.ops[0], Op::Save));
        assert!(matches!(dl.ops[1], Op::Clip(r) if r == clip));
        assert!(matches!(dl.ops.last(), Some(Op::Restore)));
    }

    #[test]
    fn draft_is_drawn_while_dragging() {
        let mut a = ann();
        a.press(pt(0.0, 0.0));
        a.motion(pt(80.0, 0.0), false);
        assert!(a.is_dragging());
        let mut dl = DisplayList::new();
        a.draw(
            &mut dl,
            &DrawOptions {
                clip: None,
                clean: false,
            },
        );
        assert!(dl.ops.iter().any(|o| matches!(o, Op::Fill(..))));
        assert!(a.shapes().is_empty());
    }
}
