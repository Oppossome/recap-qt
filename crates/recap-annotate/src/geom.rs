//! Fractional geometry in device pixels. Pointer input arrives as whole device pixels, but
//! smoothing, snapping and scaled sizes need fractions.

use recap_core::{PxPoint, PxRect};

#[derive(Debug, Clone, Copy, PartialEq, Default)]
pub struct Pt {
    pub x: f64,
    pub y: f64,
}

impl Pt {
    pub const fn new(x: f64, y: f64) -> Self {
        Self { x, y }
    }

    pub fn dist(self, o: Pt) -> f64 {
        (self.x - o.x).hypot(self.y - o.y)
    }

    pub fn offset(self, dx: f64, dy: f64) -> Pt {
        Pt::new(self.x + dx, self.y + dy)
    }

    pub fn mid(self, o: Pt) -> Pt {
        Pt::new((self.x + o.x) / 2.0, (self.y + o.y) / 2.0)
    }
}

impl From<PxPoint> for Pt {
    fn from(p: PxPoint) -> Self {
        Pt::new(p.x as f64, p.y as f64)
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Default)]
pub struct RectF {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
}

impl RectF {
    pub const fn new(x: f64, y: f64, w: f64, h: f64) -> Self {
        Self { x, y, w, h }
    }

    /// The rectangle spanned by two corners in any order.
    pub fn from_corners(a: Pt, b: Pt) -> Self {
        Self::new(
            a.x.min(b.x),
            a.y.min(b.y),
            (a.x - b.x).abs(),
            (a.y - b.y).abs(),
        )
    }

    pub fn right(&self) -> f64 {
        self.x + self.w
    }

    pub fn bottom(&self) -> f64 {
        self.y + self.h
    }

    /// Whether `p` is inside or within `pad` of the edges (edges included).
    pub fn contains(&self, p: Pt, pad: f64) -> bool {
        p.x >= self.x - pad
            && p.x <= self.right() + pad
            && p.y >= self.y - pad
            && p.y <= self.bottom() + pad
    }

    /// Grown by `m` on every side.
    pub fn inflate(&self, m: f64) -> RectF {
        RectF::new(self.x - m, self.y - m, self.w + 2.0 * m, self.h + 2.0 * m)
    }

    pub fn intersect(&self, o: &RectF) -> Option<RectF> {
        let x0 = self.x.max(o.x);
        let y0 = self.y.max(o.y);
        let x1 = self.right().min(o.right());
        let y1 = self.bottom().min(o.bottom());
        (x1 > x0 && y1 > y0).then(|| RectF::new(x0, y0, x1 - x0, y1 - y0))
    }

    /// The whole pixels this rectangle touches.
    pub fn to_px_outer(&self) -> PxRect {
        let x0 = self.x.floor() as i32;
        let y0 = self.y.floor() as i32;
        let x1 = self.right().ceil() as i32;
        let y1 = self.bottom().ceil() as i32;
        PxRect::new(x0, y0, (x1 - x0).max(0) as u32, (y1 - y0).max(0) as u32)
    }

    /// Rounded to whole pixels.
    pub fn to_px_rounded(&self) -> PxRect {
        let x0 = self.x.round() as i32;
        let y0 = self.y.round() as i32;
        let x1 = self.right().round() as i32;
        let y1 = self.bottom().round() as i32;
        PxRect::new(x0, y0, (x1 - x0).max(0) as u32, (y1 - y0).max(0) as u32)
    }
}

impl From<PxRect> for RectF {
    fn from(r: PxRect) -> Self {
        RectF::new(r.x as f64, r.y as f64, r.width as f64, r.height as f64)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn corners_and_contains() {
        let r = RectF::from_corners(Pt::new(10.0, 8.0), Pt::new(2.0, 4.0));
        assert_eq!(r, RectF::new(2.0, 4.0, 8.0, 4.0));
        assert!(r.contains(Pt::new(10.0, 8.0), 0.0));
        assert!(!r.contains(Pt::new(11.0, 8.0), 0.0));
        assert!(r.contains(Pt::new(11.0, 8.0), 1.0));
    }

    #[test]
    fn pixel_conversion() {
        let r = RectF::new(1.4, 2.6, 3.2, 1.0);
        assert_eq!(r.to_px_outer(), PxRect::new(1, 2, 4, 2));
        assert_eq!(r.to_px_rounded(), PxRect::new(1, 3, 4, 1));
    }
}
