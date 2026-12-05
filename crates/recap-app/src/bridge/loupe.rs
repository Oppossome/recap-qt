//! `Loupe`: Pick colour's magnifier (FEATURES › 01 › Pick colour). Draws the 15 × 15 frozen
//! pixels around the aim point, magnified, with a pixel grid and the centre pixel outlined,
//! clipped to a circle.
//!
//! The pixels are copied out on the GUI thread when the aim moves; `paint` only draws them.

use std::pin::Pin;

use cxx_qt::CxxQtType;
use cxx_qt_lib::QPainter;
use recap_annotate::{Painter, Path, Pen, Pt, RectF, Rgba};
use recap_core::{Frame, PxPoint, PxSize};

use crate::controller;
use crate::qt_painter::QtPainter;

/// Pixels across (odd, so one sits in the middle).
pub const CELLS: u32 = 15;

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!(<QtQuick/QQuickPaintedItem>);
        type QQuickPaintedItem;

        include!("cxx-qt-lib/qpainter.h");
        type QPainter = cxx_qt_lib::QPainter;
        include!("cxx-qt-lib/qsizef.h");
        type QSizeF = cxx_qt_lib::QSizeF;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[base = QQuickPaintedItem]
        #[qproperty(i32, screen_index, READ, WRITE = set_screen_index, NOTIFY)]
        /// The aim point, logical px on the screen.
        #[qproperty(f64, aim_x, READ, WRITE = set_aim_x, NOTIFY)]
        #[qproperty(f64, aim_y, READ, WRITE = set_aim_y, NOTIFY)]
        /// Bind to `Overlay.generation`, so a new freeze is picked up.
        #[qproperty(i32, generation, READ, WRITE = set_generation, NOTIFY)]
        type Loupe = super::LoupeRust;

        fn set_screen_index(self: Pin<&mut Loupe>, v: i32);
        fn set_aim_x(self: Pin<&mut Loupe>, v: f64);
        fn set_aim_y(self: Pin<&mut Loupe>, v: f64);
        fn set_generation(self: Pin<&mut Loupe>, v: i32);

        #[cxx_override]
        unsafe fn paint(self: Pin<&mut Loupe>, painter: *mut QPainter);
    }

    unsafe extern "RustQt" {
        #[inherit]
        fn update(self: Pin<&mut Loupe>);
        #[inherit]
        fn size(self: &Loupe) -> QSizeF;
    }

    impl cxx_qt::Constructor<(), NewArguments = (), BaseArguments = (), InitializeArguments = ()>
        for Loupe
    {
    }
}

#[derive(Default)]
pub struct LoupeRust {
    screen_index: i32,
    aim_x: f64,
    aim_y: f64,
    generation: i32,
    /// The device pixel in the middle, and the patch around it.
    centre: Option<PxPoint>,
    patch: Option<Frame>,
}

impl cxx_qt::Constructor<()> for qobject::Loupe {
    type NewArguments = ();
    type BaseArguments = ();
    type InitializeArguments = ();

    fn route_arguments(_: ()) -> ((), (), ()) {
        ((), (), ())
    }

    fn new(_: ()) -> LoupeRust {
        LoupeRust::default()
    }
}

/// The `CELLS × CELLS` pixels of `frame` centred on `c`; outside the frame is black.
pub fn patch(frame: &Frame, c: PxPoint) -> Frame {
    let half = (CELLS / 2) as i32;
    let mut out = Vec::with_capacity((CELLS * CELLS * 4) as usize);
    for dy in -half..=half {
        for dx in -half..=half {
            let px = frame
                .pixel(PxPoint::new(c.x + dx, c.y + dy))
                .unwrap_or([0, 0, 0, 255]);
            out.extend([px[0], px[1], px[2], 255]);
        }
    }
    Frame::new(PxSize::new(CELLS, CELLS), out).expect("patch size")
}

impl qobject::Loupe {
    fn set_screen_index(mut self: Pin<&mut Self>, v: i32) {
        if self.screen_index != v {
            self.as_mut().rust_mut().screen_index = v;
            self.as_mut().screen_index_changed();
            self.reload();
        }
    }

    fn set_aim_x(mut self: Pin<&mut Self>, v: f64) {
        if self.aim_x != v {
            self.as_mut().rust_mut().aim_x = v;
            self.as_mut().aim_x_changed();
            self.reload();
        }
    }

    fn set_aim_y(mut self: Pin<&mut Self>, v: f64) {
        if self.aim_y != v {
            self.as_mut().rust_mut().aim_y = v;
            self.as_mut().aim_y_changed();
            self.reload();
        }
    }

    fn set_generation(mut self: Pin<&mut Self>, v: i32) {
        if self.generation != v {
            self.as_mut().rust_mut().generation = v;
            self.as_mut().generation_changed();
            // New frames: read the pixels again even if the aim is the same.
            self.as_mut().rust_mut().centre = None;
            self.reload();
        }
    }

    fn reload(mut self: Pin<&mut Self>) {
        let Ok(screen) = usize::try_from(self.screen_index) else {
            return;
        };
        let (x, y) = (self.aim_x, self.aim_y);
        let found = controller::with(|c| {
            let s = c.scale(screen);
            let centre = PxPoint::new((x * s).floor() as i32, (y * s).floor() as i32);
            let frame = &c.desktop()?.screens.get(screen)?.frame;
            Some((centre, frame.clone()))
        });
        let Some((centre, frame)) = found else { return };
        if self.centre == Some(centre) {
            return;
        }
        let p = patch(&frame, centre);
        let mut r = self.as_mut().rust_mut();
        r.centre = Some(centre);
        r.patch = Some(p);
        self.update();
    }

    unsafe fn paint(self: Pin<&mut Self>, painter: *mut QPainter) {
        let Some(patch) = &self.patch else { return };
        // SAFETY: Qt passes a valid painter for the duration of the call.
        let Some(painter) = (unsafe { painter.as_mut() }) else {
            return;
        };
        let mut p = QtPainter::new(unsafe { Pin::new_unchecked(painter) });
        let size = self.size();
        let s = size.width().min(size.height());
        let all = RectF::new(0.0, 0.0, s, s);
        let cell = s / CELLS as f64;

        p.save();
        p.clip_path(&Path::circle(Pt::new(s / 2.0, s / 2.0), s / 2.0));
        p.image(all, patch);
        let grid = Pen::new(Rgba::BLACK.fade(0.18), 1.0);
        for i in 1..CELLS {
            let v = i as f64 * cell;
            p.stroke(&Path::line(Pt::new(v, 0.0), Pt::new(v, s)), &grid);
            p.stroke(&Path::line(Pt::new(0.0, v), Pt::new(s, v)), &grid);
        }
        // The centre pixel: white, with a thin dark edge so it shows on white too.
        let c = (CELLS / 2) as f64 * cell;
        p.stroke(
            &Path::rect(RectF::new(c - 1.5, c - 1.5, cell + 3.0, cell + 3.0)),
            &Pen::new(Rgba::BLACK, 1.0),
        );
        p.stroke(
            &Path::rect(RectF::new(c, c, cell, cell)),
            &Pen::new(Rgba::WHITE, 2.0),
        );
        p.restore();
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn patch_is_centred_and_padded() {
        let mut data = Vec::new();
        for y in 0..20u8 {
            for x in 0..20u8 {
                data.extend([x, y, 0, 255]);
            }
        }
        let f = Frame::new(PxSize::new(20, 20), data).unwrap();
        let p = patch(&f, PxPoint::new(10, 5));
        assert_eq!(p.size(), PxSize::new(15, 15));
        assert_eq!(p.pixel(PxPoint::new(7, 7)), Some([10, 5, 0, 255]), "centre");
        assert_eq!(
            p.pixel(PxPoint::new(0, 0)),
            Some([0, 0, 0, 255]),
            "off the top: black"
        );
        assert_eq!(p.pixel(PxPoint::new(0, 7)), Some([3, 5, 0, 255]));
    }
}
