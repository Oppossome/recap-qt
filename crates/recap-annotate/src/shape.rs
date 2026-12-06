//! Shapes and how they are drawn (`drawShape` in `annotate.js`).
//!
//! Every size is `size × unit`: `size` is the stroke (2 / 4 / 8) and `unit` scales it to
//! the image (device pixel ratio in 02, longest side / 1000 in 03).

use recap_core::selection::CursorHint;
use recap_core::{Frame, PxRect, PxSize};

use crate::colour::Rgba;
use crate::geom::{Pt, RectF};
use crate::painter::{Align, Cap, Painter, Pen, TextMeasure, TextRun};
use crate::path::Path;

pub const TEXT_WEIGHT: u16 = 600;
pub const STEP_WEIGHT: u16 = 700;
/// Line height as a multiple of the font size.
pub const LINE_HEIGHT: f64 = 1.2;
/// Highlighter opacity.
pub const HIGHLIGHTER_ALPHA: f64 = 0.38;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum ShapeKind {
    Pen,
    Line,
    Arrow,
    Rect,
    Ellipse,
    Highlighter,
    Text,
    Step,
    Pixelate,
}

impl ShapeKind {
    /// Drawn freehand from many points rather than two corners.
    pub fn is_freehand(self) -> bool {
        matches!(self, ShapeKind::Pen | ShapeKind::Highlighter)
    }
}

#[derive(Debug, Clone, PartialEq)]
pub struct Shape {
    pub kind: ShapeKind,
    pub colour: Rgba,
    /// Stroke size: 2, 4 or 8.
    pub size: f64,
    pub unit: f64,
    /// Freehand: every point. Two-point shapes: start, end; a line or arrow may have a
    /// third, its bend (see [`Shape::bend`]). Text and step: the anchor.
    pub points: Vec<Pt>,
    /// Text only. Lines separated by `\n`.
    pub text: String,
    /// Step only.
    pub number: u32,
}

/// Font size of text annotations.
pub fn font_px(size: f64, unit: f64) -> f64 {
    (12.0 + size * 3.0) * unit
}

impl Shape {
    pub fn new(kind: ShapeKind, colour: Rgba, size: f64, unit: f64, points: Vec<Pt>) -> Self {
        Self {
            kind,
            colour,
            size,
            unit,
            points,
            text: String::new(),
            number: 0,
        }
    }

    fn a(&self) -> Pt {
        self.points.first().copied().unwrap_or_default()
    }

    fn b(&self) -> Pt {
        self.points.get(1).copied().unwrap_or_else(|| self.a())
    }

    /// Line and arrow: whether a bend handle can curve it.
    pub fn can_bend(&self) -> bool {
        matches!(self.kind, ShapeKind::Line | ShapeKind::Arrow)
    }

    /// A curved line or arrow: the point the curve passes through halfway along. `None`
    /// when straight.
    pub fn bend(&self) -> Option<Pt> {
        if self.can_bend() {
            self.points.get(2).copied()
        } else {
            None
        }
    }

    /// The quadratic Bézier control point of a curved line or arrow.
    fn control(&self) -> Option<Pt> {
        self.bend().map(|m| control_through(self.a(), m, self.b()))
    }

    /// Straight or curved path from the start to `end`.
    fn spine(&self, end: Pt) -> Path {
        let mut path = Path::new();
        path.move_to(self.a());
        match self.control() {
            Some(c) => path.quad_to(c, end),
            None => path.line_to(end),
        };
        path
    }

    fn line_width(&self) -> f64 {
        self.size * self.unit
    }

    pub fn step_radius(&self) -> f64 {
        (10.0 + self.size * 1.5) * self.unit
    }

    pub fn font_px(&self) -> f64 {
        font_px(self.size, self.unit)
    }

    pub fn translate(&mut self, dx: f64, dy: f64) {
        for p in &mut self.points {
            *p = p.offset(dx, dy);
        }
    }

    /// Bounds used for hit-testing and the selection outline.
    pub fn bbox(&self, measure: &dyn TextMeasure) -> RectF {
        match self.kind {
            ShapeKind::Text => {
                let fs = self.font_px();
                let lines: Vec<&str> = self.text.split('\n').collect();
                let w = lines
                    .iter()
                    .map(|l| measure.width(l, fs, TEXT_WEIGHT))
                    .fold(0.0, f64::max);
                let a = self.a();
                RectF::new(a.x, a.y, w, lines.len() as f64 * fs * LINE_HEIGHT)
            }
            ShapeKind::Step => {
                let r = self.step_radius();
                let a = self.a();
                RectF::new(a.x - r, a.y - r, 2.0 * r, 2.0 * r)
            }
            _ => {
                let pad = if self.kind == ShapeKind::Highlighter {
                    self.line_width() * 2.5
                } else {
                    self.line_width() / 2.0
                };
                let (mut x0, mut y0) = (f64::INFINITY, f64::INFINITY);
                let (mut x1, mut y1) = (f64::NEG_INFINITY, f64::NEG_INFINITY);
                let curve: Vec<Pt>;
                let pts = match self.control() {
                    Some(c) => {
                        let (a, b) = (self.a(), self.b());
                        curve = (0..=CURVE_SAMPLES)
                            .map(|i| quad_at(a, c, b, i as f64 / CURVE_SAMPLES as f64))
                            .collect();
                        &curve
                    }
                    None => &self.points,
                };
                for p in pts {
                    x0 = x0.min(p.x);
                    y0 = y0.min(p.y);
                    x1 = x1.max(p.x);
                    y1 = y1.max(p.y);
                }
                if self.points.is_empty() {
                    return RectF::default();
                }
                RectF::new(x0, y0, x1 - x0, y1 - y0).inflate(pad)
            }
        }
    }

    /// Draw the shape. `base` is the image under it, needed by Pixelate.
    pub fn draw(&self, p: &mut dyn Painter, base: Option<&Frame>) {
        let u = self.unit;
        let lw = self.line_width();
        let (a, b) = (self.a(), self.b());
        match self.kind {
            ShapeKind::Pen => {
                p.stroke(&Path::smooth(&self.points), &Pen::new(self.colour, lw));
            }
            ShapeKind::Highlighter => {
                let pen = Pen::new(self.colour.fade(HIGHLIGHTER_ALPHA), lw * 4.0 + 6.0 * u)
                    .cap(Cap::Butt);
                p.stroke(&Path::smooth(&self.points), &pen);
            }
            ShapeKind::Line => p.stroke(&self.spine(b), &Pen::new(self.colour, lw)),
            ShapeKind::Arrow => self.draw_arrow(p, a, b),
            ShapeKind::Rect => {
                let path = Path::rounded_rect(RectF::from_corners(a, b), 3.0 * u);
                p.stroke(&path, &Pen::new(self.colour, lw));
            }
            ShapeKind::Ellipse => {
                p.stroke(
                    &Path::ellipse(RectF::from_corners(a, b)),
                    &Pen::new(self.colour, lw),
                );
            }
            ShapeKind::Text => self.draw_text(p, a),
            ShapeKind::Step => self.draw_step(p, a),
            ShapeKind::Pixelate => {
                if let Some(base) = base {
                    draw_pixelate(p, base, RectF::from_corners(a, b), self.size, u);
                }
            }
        }
    }

    fn draw_arrow(&self, p: &mut dyn Painter, a: Pt, b: Pt) {
        let u = self.unit;
        let lw = self.line_width();
        // The head points along the curve's direction at the end.
        let from = self.control().unwrap_or(a);
        let ang = (b.y - from.y).atan2(b.x - from.x);
        let len = a.dist(b);
        let hl = (len * 0.6).min(12.0 * u + lw * 3.0);
        let hw = hl * 0.6;
        let (cos, sin) = (ang.cos(), ang.sin());
        let shaft = self.spine(Pt::new(b.x - cos * hl * 0.8, b.y - sin * hl * 0.8));
        let head = Path::polygon(&[
            b,
            Pt::new(b.x - cos * hl - sin * hw, b.y - sin * hl + cos * hw),
            Pt::new(b.x - cos * hl + sin * hw, b.y - sin * hl - cos * hw),
        ]);
        let head_pen = Pen::new(self.colour, (lw * 0.5).max(1.0));

        let shadow = Shadow {
            alpha: 0.3,
            blur: 4.0 * u,
            dy: 1.0 * u,
        };
        shadow.stroke(p, &shaft, lw, Cap::Round);
        shadow.fill(p, &head, head_pen.width);

        p.stroke(&shaft, &Pen::new(self.colour, lw));
        p.fill(&head, self.colour);
        p.stroke(&head, &head_pen);
    }

    fn draw_text(&self, p: &mut dyn Painter, a: Pt) {
        let u = self.unit;
        let fs = self.font_px();
        let shadow = Shadow {
            alpha: 0.45,
            blur: 4.0 * u,
            dy: 1.0 * u,
        };
        for (i, line) in self.text.split('\n').enumerate() {
            if line.is_empty() {
                continue;
            }
            let rect = RectF::new(
                a.x + 2.0 * u,
                a.y + i as f64 * fs * LINE_HEIGHT + fs * 0.08,
                // Wide enough never to wrap; alignment is top-left.
                fs * (line.chars().count() as f64 + 2.0),
                fs * LINE_HEIGHT,
            );
            let run = TextRun {
                text: line.to_owned(),
                rect,
                px: fs,
                weight: TEXT_WEIGHT,
                colour: self.colour,
                align: Align::TopLeft,
            };
            shadow.text(p, &run);
            p.text(&run);
        }
    }

    fn draw_step(&self, p: &mut dyn Painter, a: Pt) {
        let u = self.unit;
        let r = self.step_radius();
        let circle = Path::circle(a, r);
        Shadow {
            alpha: 0.35,
            blur: 6.0 * u,
            dy: 2.0 * u,
        }
        .fill(p, &circle, 0.0);
        p.fill(&circle, self.colour);
        p.stroke(&circle, &Pen::new(Rgba::WHITE.fade(0.92), 2.0 * u));
        p.text(&TextRun {
            text: self.number.to_string(),
            rect: RectF::new(a.x - r, a.y - r + r * 0.06, 2.0 * r, 2.0 * r),
            px: r * 1.1,
            weight: STEP_WEIGHT,
            colour: self.colour.contrast_text(),
            align: Align::Center,
        });
    }
}

/// Points sampled along a curve for its bounds.
const CURVE_SAMPLES: usize = 16;
/// A bend dragged closer than this (× unit) to the middle of the straight line is removed.
const STRAIGHT_SNAP: f64 = 4.0;

/// The control point of the quadratic Bézier from `a` to `b` that passes through `m`
/// halfway along (t = ½).
fn control_through(a: Pt, m: Pt, b: Pt) -> Pt {
    Pt::new(2.0 * m.x - (a.x + b.x) / 2.0, 2.0 * m.y - (a.y + b.y) / 2.0)
}

fn quad_at(a: Pt, c: Pt, b: Pt, t: f64) -> Pt {
    let s = 1.0 - t;
    Pt::new(
        s * s * a.x + 2.0 * s * t * c.x + t * t * b.x,
        s * s * a.y + 2.0 * s * t * c.y + t * t * b.y,
    )
}

/// A handle on the selected shape that reshapes it when dragged.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Handle {
    /// The ends of a line or arrow.
    Start,
    End,
    /// The middle of a line or arrow: dragging it curves the line.
    Bend,
    /// Corners and edges of a box (rectangle, ellipse, pixelate).
    NorthWest,
    NorthEast,
    SouthEast,
    SouthWest,
    North,
    East,
    South,
    West,
}

impl Handle {
    pub fn cursor(self) -> CursorHint {
        match self {
            Handle::Start | Handle::End | Handle::Bend => CursorHint::Crosshair,
            Handle::NorthWest | Handle::SouthEast => CursorHint::ResizeDiagonalDown,
            Handle::NorthEast | Handle::SouthWest => CursorHint::ResizeDiagonalUp,
            Handle::North | Handle::South => CursorHint::ResizeVertical,
            Handle::East | Handle::West => CursorHint::ResizeHorizontal,
        }
    }
}

impl Shape {
    /// This shape's handles and where they are. Ends and corners come first, so they win
    /// where handles overlap on a small shape.
    pub fn handles(&self) -> Vec<(Handle, Pt)> {
        let (a, b) = (self.a(), self.b());
        match self.kind {
            ShapeKind::Line | ShapeKind::Arrow => vec![
                (Handle::Start, a),
                (Handle::End, b),
                (Handle::Bend, self.bend().unwrap_or_else(|| a.mid(b))),
            ],
            ShapeKind::Rect | ShapeKind::Ellipse | ShapeKind::Pixelate => {
                let r = RectF::from_corners(a, b);
                let (l, t, rt, bt) = (r.x, r.y, r.right(), r.bottom());
                let (cx, cy) = (l + r.w / 2.0, t + r.h / 2.0);
                vec![
                    (Handle::NorthWest, Pt::new(l, t)),
                    (Handle::NorthEast, Pt::new(rt, t)),
                    (Handle::SouthEast, Pt::new(rt, bt)),
                    (Handle::SouthWest, Pt::new(l, bt)),
                    (Handle::North, Pt::new(cx, t)),
                    (Handle::East, Pt::new(rt, cy)),
                    (Handle::South, Pt::new(cx, bt)),
                    (Handle::West, Pt::new(l, cy)),
                ]
            }
            _ => Vec::new(),
        }
    }

    /// This shape with handle `h` dragged to `p`; `self` is the shape as it was when the
    /// drag started. `shift` snaps an end to 45°, keeps a box square from a corner and
    /// keeps a bend symmetric.
    pub fn with_handle(&self, h: Handle, p: Pt, shift: bool) -> Shape {
        let mut s = self.clone();
        let (a, b) = (self.a(), self.b());
        match h {
            Handle::Start | Handle::End => {
                let (i, moved, fixed) = if h == Handle::Start {
                    (0, a, b)
                } else {
                    (1, b, a)
                };
                let p = if shift { snap_45(fixed, p) } else { p };
                s.points[i] = p;
                // The bend keeps its place relative to the middle of the line.
                if let Some(m) = self.bend() {
                    s.points[2] = m.offset((p.x - moved.x) / 2.0, (p.y - moved.y) / 2.0);
                }
            }
            Handle::Bend => {
                let p = if shift { onto_bisector(a, b, p) } else { p };
                s.points.truncate(2);
                if p.dist(a.mid(b)) >= STRAIGHT_SNAP * self.unit {
                    s.points.push(p);
                }
            }
            _ => {
                let r = RectF::from_corners(a, b);
                let (mut l, mut t, mut rt, mut bt) = (r.x, r.y, r.right(), r.bottom());
                // A corner moves against the opposite one, which stays put.
                let corner = |fx: f64, fy: f64| {
                    let q = if shift {
                        square_from(Pt::new(fx, fy), p)
                    } else {
                        p
                    };
                    (q.x, q.y)
                };
                match h {
                    Handle::NorthWest => (l, t) = corner(rt, bt),
                    Handle::NorthEast => (rt, t) = corner(l, bt),
                    Handle::SouthEast => (rt, bt) = corner(l, t),
                    Handle::SouthWest => (l, bt) = corner(rt, t),
                    Handle::North => t = p.y,
                    Handle::South => bt = p.y,
                    Handle::East => rt = p.x,
                    Handle::West => l = p.x,
                    Handle::Start | Handle::End | Handle::Bend => unreachable!(),
                }
                // Dragging past the opposite side flips the box.
                let r = RectF::from_corners(Pt::new(l, t), Pt::new(rt, bt));
                s.points = vec![Pt::new(r.x, r.y), Pt::new(r.right(), r.bottom())];
            }
        }
        s
    }
}

/// `p` turned to the nearest 45° direction from `a`, at the same distance.
pub(crate) fn snap_45(a: Pt, p: Pt) -> Pt {
    let step = std::f64::consts::FRAC_PI_4;
    let ang = ((p.y - a.y).atan2(p.x - a.x) / step).round() * step;
    let len = a.dist(p);
    Pt::new(a.x + ang.cos() * len, a.y + ang.sin() * len)
}

/// The far corner of the square from `a` towards `p`, sized by the longer side.
pub(crate) fn square_from(a: Pt, p: Pt) -> Pt {
    let s = (p.x - a.x).abs().max((p.y - a.y).abs());
    let sign = |d: f64| if d < 0.0 { -1.0 } else { 1.0 };
    Pt::new(a.x + sign(p.x - a.x) * s, a.y + sign(p.y - a.y) * s)
}

/// `p` moved onto the line through the middle of `a`–`b` at right angles to it.
fn onto_bisector(a: Pt, b: Pt, p: Pt) -> Pt {
    let len = a.dist(b);
    if len == 0.0 {
        return p;
    }
    let mid = a.mid(b);
    let (nx, ny) = (-(b.y - a.y) / len, (b.x - a.x) / len);
    let d = (p.x - mid.x) * nx + (p.y - mid.y) * ny;
    Pt::new(mid.x + nx * d, mid.y + ny * d)
}

/// A soft drop shadow. QPainter has no blur, so the shadow is built from a few widening,
/// faint copies of the shape, offset by `dy`.
struct Shadow {
    alpha: f64,
    blur: f64,
    dy: f64,
}

impl Shadow {
    const PASSES: u32 = 3;

    fn layer_alpha(&self) -> f64 {
        self.alpha / Self::PASSES as f64
    }

    fn stroke(&self, p: &mut dyn Painter, path: &Path, width: f64, cap: Cap) {
        let path = path.translated(0.0, self.dy);
        let c = Rgba::shadow(self.layer_alpha());
        for i in 0..Self::PASSES {
            let w = width + self.blur * (i as f64 + 0.5) * 0.6;
            p.stroke(&path, &Pen::new(c, w).cap(cap));
        }
    }

    /// Shadow of a filled shape whose outline is stroked `outline` wide.
    fn fill(&self, p: &mut dyn Painter, path: &Path, outline: f64) {
        let path = path.translated(0.0, self.dy);
        let c = Rgba::shadow(self.layer_alpha());
        p.fill(&path, c);
        for i in 0..Self::PASSES - 1 {
            let w = outline + self.blur * (i as f64 + 1.0) * 0.6;
            p.stroke(&path, &Pen::new(c, w));
        }
    }

    fn text(&self, p: &mut dyn Painter, run: &TextRun) {
        let r = self.blur * 0.35;
        let offsets = [(0.0, 0.0), (-r, 0.0), (r, 0.0), (0.0, -r), (0.0, r)];
        let c = Rgba::shadow(self.alpha / 2.5);
        for (dx, dy) in offsets {
            let mut s = run.clone();
            s.rect.x += dx;
            s.rect.y += self.dy + dy;
            s.colour = c;
            p.text(&s);
        }
    }
}

/// Block size of Pixelate for a stroke size.
pub fn pixelate_block(size: f64, unit: f64) -> f64 {
    ((size * 2.0 + 4.0) * unit).max(4.0)
}

fn draw_pixelate(p: &mut dyn Painter, base: &Frame, r: RectF, size: f64, unit: f64) {
    let bounds = PxRect::new(0, 0, base.width(), base.height());
    let Some(region) = r.to_px_rounded().intersect(&bounds) else {
        return;
    };
    let small = pixelate(base, region, pixelate_block(size, unit));
    p.image(RectF::from(region), &small);
}

/// One pixel per block of `region`: the average of up to 4 × 4 samples spread over the
/// block, so cost depends on the block count rather than the region's area.
pub fn pixelate(base: &Frame, region: PxRect, block: f64) -> Frame {
    let sw = (region.width as f64 / block).ceil().max(1.0) as u32;
    let sh = (region.height as f64 / block).ceil().max(1.0) as u32;
    let mut out = Vec::with_capacity((sw * sh * 4) as usize);
    let data = base.data();
    let stride = base.stride();
    const SAMPLES: u32 = 4;
    for by in 0..sh {
        let y0 = region.y as u32 + by * region.height / sh;
        let y1 = (region.y as u32 + (by + 1) * region.height / sh).max(y0 + 1);
        for bx in 0..sw {
            let x0 = region.x as u32 + bx * region.width / sw;
            let x1 = (region.x as u32 + (bx + 1) * region.width / sw).max(x0 + 1);
            let mut sum = [0u32; 4];
            let mut n = 0;
            for sy in 0..SAMPLES {
                let y = y0 + (y1 - y0) * (2 * sy + 1) / (2 * SAMPLES);
                for sx in 0..SAMPLES {
                    let x = x0 + (x1 - x0) * (2 * sx + 1) / (2 * SAMPLES);
                    let i = y as usize * stride + x as usize * 4;
                    for (s, v) in sum.iter_mut().zip(&data[i..i + 4]) {
                        *s += *v as u32;
                    }
                    n += 1;
                }
            }
            out.extend(sum.map(|s| ((s + n / 2) / n) as u8));
        }
    }
    Frame::new(PxSize::new(sw, sh), out).expect("pixelated frame size")
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::painter::{ApproxMeasure, DisplayList, Op};

    fn shape(kind: ShapeKind, pts: &[(f64, f64)]) -> Shape {
        Shape::new(
            kind,
            Rgba::rgb(255, 0, 0),
            4.0,
            1.0,
            pts.iter().map(|&(x, y)| Pt::new(x, y)).collect(),
        )
    }

    #[test]
    fn bbox_pads_by_stroke() {
        let s = shape(ShapeKind::Line, &[(10.0, 10.0), (30.0, 20.0)]);
        assert_eq!(s.bbox(&ApproxMeasure), RectF::new(8.0, 8.0, 24.0, 14.0));
        let h = shape(ShapeKind::Highlighter, &[(10.0, 10.0), (30.0, 10.0)]);
        assert_eq!(h.bbox(&ApproxMeasure).y, 0.0);
    }

    #[test]
    fn text_bbox_uses_measure_and_lines() {
        let mut s = shape(ShapeKind::Text, &[(0.0, 0.0)]);
        s.text = "ab\nabcd".into();
        let b = s.bbox(&ApproxMeasure);
        let fs = font_px(4.0, 1.0);
        assert_eq!(b.w, 4.0 * fs * 0.56);
        assert_eq!(b.h, 2.0 * fs * LINE_HEIGHT);
    }

    #[test]
    fn arrow_draws_shadow_then_shaft_and_head() {
        let s = shape(ShapeKind::Arrow, &[(0.0, 0.0), (100.0, 0.0)]);
        let mut dl = DisplayList::new();
        s.draw(&mut dl, None);
        let fills = dl
            .ops
            .iter()
            .filter(|o| matches!(o, Op::Fill(_, c) if *c == s.colour))
            .count();
        assert_eq!(fills, 1, "the head is filled in the shape colour once");
        assert!(
            dl.ops
                .iter()
                .any(|o| matches!(o, Op::Stroke(_, pen) if pen.colour == s.colour)),
            "the shaft is stroked in the shape colour"
        );
    }

    #[test]
    fn highlighter_is_translucent_and_wide() {
        let stroke = |kind| {
            let mut dl = DisplayList::new();
            shape(kind, &[(0.0, 0.0), (10.0, 0.0)]).draw(&mut dl, None);
            dl.ops.into_iter().find_map(|o| match o {
                Op::Stroke(_, pen) => Some(pen),
                _ => None,
            })
        };
        let marker = stroke(ShapeKind::Highlighter).expect("a stroke");
        let pen = stroke(ShapeKind::Pen).expect("a stroke");
        assert!(marker.colour.a < 255, "translucent");
        assert!(
            marker.width > pen.width,
            "wider than a pen of the same size"
        );
        assert_eq!(marker.cap, Cap::Butt);
    }

    #[test]
    fn step_number_contrasts() {
        let mut s = shape(ShapeKind::Step, &[(50.0, 50.0)]);
        s.colour = Rgba::rgb(0xff, 0xd2, 0x3f);
        s.number = 7;
        let mut dl = DisplayList::new();
        s.draw(&mut dl, None);
        let Some(Op::Text(run)) = dl.ops.last() else {
            panic!("number drawn last")
        };
        assert_eq!(run.text, "7");
        assert_eq!(run.colour, Rgba::NEAR_BLACK);
        assert_eq!(run.align, Align::Center);
    }

    #[test]
    fn pixelate_averages_blocks() {
        // Left half black, right half white: 2 blocks across.
        let w = 16u32;
        let mut data = Vec::new();
        for _y in 0..8 {
            for x in 0..w {
                let v = if x < 8 { 0 } else { 255 };
                data.extend([v, v, v, 255]);
            }
        }
        let f = Frame::new(PxSize::new(w, 8), data).unwrap();
        let small = pixelate(&f, PxRect::new(0, 0, 16, 8), 8.0);
        assert_eq!(small.size(), PxSize::new(2, 1));
        assert_eq!(
            small.pixel(recap_core::PxPoint::new(0, 0)),
            Some([0, 0, 0, 255])
        );
        assert_eq!(
            small.pixel(recap_core::PxPoint::new(1, 0)),
            Some([255, 255, 255, 255])
        );
    }

    #[test]
    fn pixelate_is_clipped_to_the_image() {
        let f = Frame::filled(PxSize::new(20, 20), [9, 9, 9, 255]);
        let s = shape(ShapeKind::Pixelate, &[(-10.0, -10.0), (10.0, 30.0)]);
        let mut dl = DisplayList::new();
        s.draw(&mut dl, Some(&f));
        let r = dl
            .ops
            .iter()
            .find_map(|o| match o {
                Op::Image(r, _) => Some(*r),
                _ => None,
            })
            .expect("an image");
        assert_eq!(r, RectF::new(0.0, 0.0, 10.0, 20.0));
    }
}
