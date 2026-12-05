//! The [`Painter`] trait: the few drawing calls annotations need. The app implements it
//! over `QPainter`; [`DisplayList`] records calls so they can be replayed later (on Qt's
//! render thread) or asserted on in tests.

use recap_core::Frame;

use crate::colour::Rgba;
use crate::geom::RectF;
use crate::path::Path;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Cap {
    Round,
    Butt,
}

/// How a path is stroked. Joins are always round.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Pen {
    pub colour: Rgba,
    pub width: f64,
    pub cap: Cap,
    /// Dash and gap lengths in pixels.
    pub dash: Option<[f64; 2]>,
}

impl Pen {
    pub fn new(colour: Rgba, width: f64) -> Self {
        Self {
            colour,
            width,
            cap: Cap::Round,
            dash: None,
        }
    }

    pub fn cap(self, cap: Cap) -> Self {
        Self { cap, ..self }
    }

    pub fn dash(self, on: f64, off: f64) -> Self {
        Self {
            dash: Some([on, off]),
            ..self
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Align {
    /// Text starts at the rectangle's top-left corner.
    TopLeft,
    /// Text is centred in the rectangle.
    Center,
}

/// One line of text.
#[derive(Debug, Clone, PartialEq)]
pub struct TextRun {
    pub text: String,
    pub rect: RectF,
    /// Font size in pixels.
    pub px: f64,
    /// CSS-style weight: 400 regular, 600 semi-bold, 700 bold.
    pub weight: u16,
    pub colour: Rgba,
    pub align: Align,
}

pub trait Painter {
    fn save(&mut self);
    fn restore(&mut self);
    /// Intersect the clip with `r`.
    fn clip(&mut self, r: RectF);
    fn stroke(&mut self, path: &Path, pen: &Pen);
    /// Fill with the even-odd rule.
    fn fill(&mut self, path: &Path, colour: Rgba);
    fn text(&mut self, run: &TextRun);
    /// Draw `frame` stretched over `target` with nearest-neighbour sampling (pixelate).
    fn image(&mut self, target: RectF, frame: &Frame);
}

/// Text widths, for hit-testing and selection outlines. The app measures with Qt's font
/// metrics; tests and headless use [`ApproxMeasure`].
pub trait TextMeasure {
    /// Advance width of one line of `text` at `px` pixels and `weight`.
    fn width(&self, text: &str, px: f64, weight: u16) -> f64;
}

/// Roughly Inter's average advance: good enough for hit-testing without fonts.
#[derive(Debug, Clone, Copy, Default)]
pub struct ApproxMeasure;

impl TextMeasure for ApproxMeasure {
    fn width(&self, text: &str, px: f64, _weight: u16) -> f64 {
        text.chars().count() as f64 * px * 0.56
    }
}

/// A recorded drawing call.
#[derive(Debug, Clone)]
pub enum Op {
    Save,
    Restore,
    Clip(RectF),
    Stroke(Path, Pen),
    Fill(Path, Rgba),
    Text(TextRun),
    Image(RectF, Frame),
}

/// A [`Painter`] that records calls.
#[derive(Debug, Clone, Default)]
pub struct DisplayList {
    pub ops: Vec<Op>,
}

impl DisplayList {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn is_empty(&self) -> bool {
        self.ops.is_empty()
    }

    pub fn replay(&self, p: &mut dyn Painter) {
        for op in &self.ops {
            match op {
                Op::Save => p.save(),
                Op::Restore => p.restore(),
                Op::Clip(r) => p.clip(*r),
                Op::Stroke(path, pen) => p.stroke(path, pen),
                Op::Fill(path, c) => p.fill(path, *c),
                Op::Text(run) => p.text(run),
                Op::Image(r, f) => p.image(*r, f),
            }
        }
    }
}

impl Painter for DisplayList {
    fn save(&mut self) {
        self.ops.push(Op::Save);
    }
    fn restore(&mut self) {
        self.ops.push(Op::Restore);
    }
    fn clip(&mut self, r: RectF) {
        self.ops.push(Op::Clip(r));
    }
    fn stroke(&mut self, path: &Path, pen: &Pen) {
        self.ops.push(Op::Stroke(path.clone(), *pen));
    }
    fn fill(&mut self, path: &Path, colour: Rgba) {
        self.ops.push(Op::Fill(path.clone(), colour));
    }
    fn text(&mut self, run: &TextRun) {
        self.ops.push(Op::Text(run.clone()));
    }
    fn image(&mut self, target: RectF, frame: &Frame) {
        self.ops.push(Op::Image(target, frame.clone()));
    }
}
