//! [`QtPainter`]: draws a `recap_annotate::DisplayList` over a `QPainter`, for the on-screen
//! `AnnotationCanvas` and for flattening exports alike (architecture §04 › recap-annotate).

use std::pin::Pin;

use cxx_qt_lib::QPainter;
use recap_annotate::{Align, Cap, DisplayList, Op, Path, Pen, RectF, Rgba, TextMeasure, TextRun};
use recap_beautify::{Beautify, Layout};
use recap_core::{Frame, PxRect, PxSize};

use crate::bridge::native::ffi;

pub struct QtPainter<'a> {
    p: Pin<&'a mut QPainter>,
}

impl<'a> QtPainter<'a> {
    pub fn new(p: Pin<&'a mut QPainter>) -> Self {
        Self { p }
    }

    /// Make the recorded drawing calls, in order.
    pub fn replay(&mut self, list: &DisplayList) {
        for op in &list.ops {
            match op {
                Op::Save => self.save(),
                Op::Restore => self.restore(),
                Op::Clip(r) => self.clip(*r),
                Op::Stroke(path, pen) => self.stroke(path, pen),
                Op::Fill(path, c) => self.fill(path, *c),
                Op::Text(run) => self.text(run),
                Op::Image(r, f) => self.image(*r, f),
            }
        }
    }

    pub fn save(&mut self) {
        self.p.as_mut().save();
    }

    pub fn restore(&mut self) {
        self.p.as_mut().restore();
    }

    fn clip(&mut self, r: RectF) {
        ffi::paint_clip(self.p.as_mut(), r.x, r.y, r.w, r.h);
    }

    pub fn stroke(&mut self, path: &Path, pen: &Pen) {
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

    pub fn scale(&mut self, s: f64) {
        ffi::paint_scale(self.p.as_mut(), s);
    }

    pub fn translate(&mut self, dx: f64, dy: f64) {
        ffi::paint_translate(self.p.as_mut(), dx, dy);
    }

    /// Fill `r` with a two-colour linear gradient from `a` to `b`.
    pub fn gradient(&mut self, r: RectF, a: (f64, f64), b: (f64, f64), colours: [Rgba; 2]) {
        ffi::paint_linear_gradient(
            self.p.as_mut(),
            r.x,
            r.y,
            r.w,
            r.h,
            a.0,
            a.1,
            b.0,
            b.1,
            colours[0].argb(),
            colours[1].argb(),
        );
    }

    pub fn clip_path(&mut self, path: &Path) {
        ffi::paint_clip_path(self.p.as_mut(), &path.encode());
    }

    /// Draw `frame` over `target` with nearest-neighbour sampling (pixelate, the loupe).
    pub fn image(&mut self, target: RectF, frame: &Frame) {
        self.draw_image(target, frame, false);
    }

    /// Draw `frame` scaled smoothly over `target`.
    pub fn image_smooth(&mut self, target: RectF, frame: &Frame) {
        self.draw_image(target, frame, true);
    }

    fn draw_image(&mut self, target: RectF, frame: &Frame, smooth: bool) {
        ffi::paint_image(
            self.p.as_mut(),
            target.x,
            target.y,
            target.w,
            target.h,
            frame.data(),
            frame.width() as i32,
            frame.height() as i32,
            smooth,
        );
    }

    /// The Beautify frame: gradient background, shadow, then `image` with rounded
    /// corners, all at `scale` from the origin. Without Beautify, just the image.
    pub fn beautified(
        &mut self,
        image: &Frame,
        l: &Layout,
        colours: [Rgba; 2],
        shadow: Option<&(Frame, (f64, f64))>,
        scale: f64,
    ) {
        let canvas = RectF::new(
            0.0,
            0.0,
            l.canvas.width as f64 * scale,
            l.canvas.height as f64 * scale,
        );
        if let Some((a, b)) = l.gradient {
            let s = |p: (f64, f64)| (p.0 * scale, p.1 * scale);
            self.gradient(canvas, s(a), s(b), colours);
        }
        if let Some((frame, (x, y))) = shadow {
            let r = RectF::new(*x, *y, frame.width() as f64, frame.height() as f64);
            self.image_smooth(r, frame);
        }
        let target = RectF::new(
            l.image.x * scale,
            l.image.y * scale,
            l.image.w * scale,
            l.image.h * scale,
        );
        self.save();
        if l.radius > 0.0 {
            self.clip_path(&Path::rounded_rect(target, l.radius * scale));
        }
        self.image_smooth(target, image);
        self.restore();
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
        painter.replay(ops);
        // Dropping the canvas ends painting before `pixels` is read.
    }
    Frame::new(PxSize::new(w, h), pixels).ok()
}

/// The editor's export: `flat` (the image with its annotations) in its Beautify frame, at
/// `scale` (1× or 2×). Without Beautify it is `flat` scaled.
pub fn compose(flat: &Frame, b: &Beautify, scale: f64) -> Option<Frame> {
    let l = recap_beautify::layout(flat.size(), b);
    let w = (l.canvas.width as f64 * scale).round().max(1.0) as u32;
    let h = (l.canvas.height as f64 * scale).round().max(1.0) as u32;
    let colours = [
        Rgba::parse_hex(&b.colours[0]).unwrap_or(Rgba::BLACK),
        Rgba::parse_hex(&b.colours[1]).unwrap_or(Rgba::BLACK),
    ];
    let shadow = recap_beautify::shadow_image(&l, scale);
    let mut pixels = vec![0u8; w as usize * h as usize * 4];
    {
        let mut canvas = ffi::image_canvas_new(&mut pixels, w as i32, h as i32);
        let canvas = canvas.as_mut()?;
        let mut painter = QtPainter::new(ffi::image_canvas_painter(canvas));
        painter.beautified(flat, &l, colours, shadow.as_ref(), scale);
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

    #[test]
    fn compose_frames_the_image() {
        let flat = Frame::filled(PxSize::new(100, 50), [255, 0, 0, 255]);
        let b = Beautify::default();
        let out = compose(&flat, &b, 1.0).unwrap();
        // 64 px padding on each side.
        assert_eq!(out.size(), PxSize::new(228, 178));
        // The image in the middle, the gradient (opaque, not red) in the corner.
        assert_eq!(out.pixel(PxPoint::new(114, 89)), Some([255, 0, 0, 255]));
        let corner = out.pixel(PxPoint::new(1, 1)).unwrap();
        assert_eq!(corner[3], 255);
        assert_ne!(corner, [255, 0, 0, 255]);
        // 2× doubles everything.
        assert_eq!(
            compose(&flat, &b, 2.0).unwrap().size(),
            PxSize::new(456, 356)
        );
        // Off: just the image.
        let off = Beautify {
            enabled: false,
            ..b
        };
        assert_eq!(compose(&flat, &off, 1.0).unwrap(), flat);
    }
}
