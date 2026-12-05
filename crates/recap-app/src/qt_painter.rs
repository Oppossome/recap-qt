//! [`QtPainter`]: `recap_annotate::Painter` over a `QPainter`, used for the on-screen
//! `AnnotationCanvas` and for flattening exports alike (architecture §04 › recap-annotate).

use std::pin::Pin;

use cxx_qt_lib::QPainter;
use recap_annotate::{
    Align, Cap, DisplayList, Painter, Path, Pen, RectF, Rgba, TextMeasure, TextRun,
};
use recap_core::{Frame, PxRect, PxSize};

use crate::bridge::native::ffi;

pub struct QtPainter<'a> {
    p: Pin<&'a mut QPainter>,
}

impl<'a> QtPainter<'a> {
    pub fn new(p: Pin<&'a mut QPainter>) -> Self {
        Self { p }
    }

    pub fn scale(&mut self, s: f64) {
        ffi::paint_scale(self.p.as_mut(), s);
    }

    pub fn translate(&mut self, dx: f64, dy: f64) {
        ffi::paint_translate(self.p.as_mut(), dx, dy);
    }
}

impl Painter for QtPainter<'_> {
    fn save(&mut self) {
        self.p.as_mut().save();
    }

    fn restore(&mut self) {
        self.p.as_mut().restore();
    }

    fn clip(&mut self, r: RectF) {
        ffi::paint_clip(self.p.as_mut(), r.x, r.y, r.w, r.h);
    }

    fn stroke(&mut self, path: &Path, pen: &Pen) {
        let [on, off] = pen.dash.unwrap_or([0.0, 0.0]);
        ffi::paint_stroke(
            self.p.as_mut(),
            &path.encode(),
            pen.colour.argb(),
            pen.width,
            pen.cap == Cap::Round,
            on,
            off,
        );
    }

    fn fill(&mut self, path: &Path, colour: Rgba) {
        ffi::paint_fill(self.p.as_mut(), &path.encode(), colour.argb());
    }

    fn text(&mut self, run: &TextRun) {
        let r = run.rect;
        ffi::paint_text(
            self.p.as_mut(),
            r.x,
            r.y,
            r.w,
            r.h,
            run.align == Align::Center,
            run.px,
            run.weight as i32,
            &run.text,
            run.colour.argb(),
        );
    }

    fn image(&mut self, target: RectF, frame: &Frame) {
        ffi::paint_image(
            self.p.as_mut(),
            target.x,
            target.y,
            target.w,
            target.h,
            frame.data(),
            frame.width() as i32,
            frame.height() as i32,
        );
    }
}

/// Text widths from Qt's font metrics, in the font the painter uses. GUI thread only.
pub struct QtMeasure;

impl TextMeasure for QtMeasure {
    fn width(&self, text: &str, px: f64, weight: u16) -> f64 {
        ffi::text_width(text, px, weight as i32)
    }
}

pub fn qt_measure() -> Box<dyn TextMeasure> {
    Box::new(QtMeasure)
}

/// Draw `ops` over a copy of `frame`. `region` is where the frame sits in the coordinate
/// space the ops were recorded in.
pub fn render_over(frame: &Frame, region: PxRect, ops: &DisplayList) -> Option<Frame> {
    let (w, h) = (frame.width(), frame.height());
    let mut pixels = frame.data().to_vec();
    {
        let mut canvas = ffi::image_canvas_new(&mut pixels, w as i32, h as i32);
        let canvas = canvas.as_mut()?;
        let mut painter = QtPainter::new(ffi::image_canvas_painter(canvas));
        painter.translate(-region.x as f64, -region.y as f64);
        ops.replay(&mut painter);
        // Dropping the canvas ends painting before `pixels` is read.
    }
    Frame::new(PxSize::new(w, h), pixels).ok()
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_annotate::Pt;
    use recap_core::PxPoint;

    // Paths only: text needs a QGuiApplication for its font database.
    #[test]
    fn render_over_draws_in_region_space() {
        let frame = Frame::filled(PxSize::new(40, 20), [0, 0, 0, 255]);
        let region = PxRect::new(100, 50, 40, 20);
        let mut ops = DisplayList::new();
        // A square at (110, 55)–(120, 65) in screen space: (10, 5)–(20, 15) in the frame.
        ops.fill(
            &Path::rect(RectF::new(110.0, 55.0, 10.0, 10.0)),
            Rgba::rgb(255, 0, 0),
        );
        // Clipped away entirely.
        ops.clip(RectF::new(0.0, 0.0, 1.0, 1.0));
        ops.stroke(
            &Path::line(Pt::new(100.0, 60.0), Pt::new(140.0, 60.0)),
            &Pen::new(Rgba::WHITE, 4.0),
        );
        let out = render_over(&frame, region, &ops).unwrap();
        assert_eq!(out.size(), frame.size());
        assert_eq!(out.pixel(PxPoint::new(15, 10)), Some([255, 0, 0, 255]));
        assert_eq!(out.pixel(PxPoint::new(5, 10)), Some([0, 0, 0, 255]));
        assert_eq!(out.pixel(PxPoint::new(30, 10)), Some([0, 0, 0, 255]));
        assert_eq!(
            frame.pixel(PxPoint::new(15, 10)),
            Some([0, 0, 0, 255]),
            "input untouched"
        );
    }

    #[test]
    fn pixelate_image_is_not_smoothed() {
        let frame = Frame::filled(PxSize::new(8, 4), [0, 0, 0, 255]);
        let small =
            Frame::new(PxSize::new(2, 1), vec![255, 255, 255, 255, 0, 0, 255, 255]).unwrap();
        let mut ops = DisplayList::new();
        ops.image(RectF::new(0.0, 0.0, 8.0, 4.0), &small);
        let out = render_over(&frame, PxRect::new(0, 0, 8, 4), &ops).unwrap();
        assert_eq!(out.pixel(PxPoint::new(3, 2)), Some([255, 255, 255, 255]));
        assert_eq!(out.pixel(PxPoint::new(4, 2)), Some([0, 0, 255, 255]));
    }
}
