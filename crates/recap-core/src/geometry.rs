//! Geometry in **device pixels**.
//!
//! Every model in Rust works in device pixels (see architecture §07). QML works in
//! logical pixels and the bridges convert at the boundary, using [`Scale`].

use serde::{Deserialize, Serialize};

/// A point in device pixels.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub struct PxPoint {
    pub x: i32,
    pub y: i32,
}

impl PxPoint {
    pub const fn new(x: i32, y: i32) -> Self {
        Self { x, y }
    }
}

/// A size in device pixels. Never negative.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub struct PxSize {
    pub width: u32,
    pub height: u32,
}

impl PxSize {
    pub const fn new(width: u32, height: u32) -> Self {
        Self { width, height }
    }

    /// Scaled down, keeping the aspect ratio, to fit in `max` (each side at least 1).
    /// Unchanged when it already fits.
    pub fn fit_within(self, max: PxSize) -> PxSize {
        if max.is_empty()
            || self.is_empty()
            || (self.width <= max.width && self.height <= max.height)
        {
            return self;
        }
        let k = (max.width as f64 / self.width as f64).min(max.height as f64 / self.height as f64);
        PxSize::new(
            ((self.width as f64 * k).round() as u32).max(1),
            ((self.height as f64 * k).round() as u32).max(1),
        )
    }

    pub const fn is_empty(&self) -> bool {
        self.width == 0 || self.height == 0
    }

    /// Both sides rounded down to even numbers, as the video encoder needs
    /// (FEATURES › 04 › Area selection).
    pub const fn round_even(self) -> Self {
        Self {
            width: self.width & !1,
            height: self.height & !1,
        }
    }

    pub fn longest(&self) -> u32 {
        self.width.max(self.height)
    }

    /// The `W × H` label used throughout the UI.
    pub fn label(&self) -> String {
        format!("{} × {}", self.width, self.height)
    }
}

/// A rectangle in device pixels: origin plus size.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
pub struct PxRect {
    pub x: i32,
    pub y: i32,
    pub width: u32,
    pub height: u32,
}

impl PxRect {
    pub const fn new(x: i32, y: i32, width: u32, height: u32) -> Self {
        Self {
            x,
            y,
            width,
            height,
        }
    }

    pub const fn from_origin_size(origin: PxPoint, size: PxSize) -> Self {
        Self::new(origin.x, origin.y, size.width, size.height)
    }

    /// The rectangle spanned by two corner points, in any order (a drag).
    pub fn from_corners(a: PxPoint, b: PxPoint) -> Self {
        let x0 = a.x.min(b.x);
        let y0 = a.y.min(b.y);
        let x1 = a.x.max(b.x);
        let y1 = a.y.max(b.y);
        Self::new(x0, y0, (x1 - x0) as u32, (y1 - y0) as u32)
    }

    pub const fn origin(&self) -> PxPoint {
        PxPoint::new(self.x, self.y)
    }

    pub const fn size(&self) -> PxSize {
        PxSize::new(self.width, self.height)
    }

    pub const fn right(&self) -> i32 {
        self.x + self.width as i32
    }

    pub const fn bottom(&self) -> i32 {
        self.y + self.height as i32
    }

    pub const fn is_empty(&self) -> bool {
        self.width == 0 || self.height == 0
    }

    /// Whether `p` lies inside (right and bottom edges excluded).
    pub const fn contains(&self, p: PxPoint) -> bool {
        p.x >= self.x && p.y >= self.y && p.x < self.right() && p.y < self.bottom()
    }

    /// Whether `other` lies completely inside `self`.
    pub const fn contains_rect(&self, other: &PxRect) -> bool {
        other.x >= self.x
            && other.y >= self.y
            && other.right() <= self.right()
            && other.bottom() <= self.bottom()
    }

    /// Every coordinate multiplied by `k`, rounded (from one resolution to another).
    pub fn scaled(&self, k: f64) -> PxRect {
        let r = |v: f64| (v * k).round();
        PxRect::new(
            r(self.x as f64) as i32,
            r(self.y as f64) as i32,
            r(self.width as f64) as u32,
            r(self.height as f64) as u32,
        )
    }

    /// The overlap of two rectangles, or `None` if they do not overlap.
    pub fn intersect(&self, other: &PxRect) -> Option<PxRect> {
        let x0 = self.x.max(other.x);
        let y0 = self.y.max(other.y);
        let x1 = self.right().min(other.right());
        let y1 = self.bottom().min(other.bottom());
        (x1 > x0 && y1 > y0).then(|| PxRect::new(x0, y0, (x1 - x0) as u32, (y1 - y0) as u32))
    }

    /// Move the rectangle so it lies inside `bounds`, keeping its size where possible
    /// (moving a selection "stays within screen bounds", FEATURES › 02).
    pub fn clamp_into(&self, bounds: &PxRect) -> PxRect {
        let width = self.width.min(bounds.width);
        let height = self.height.min(bounds.height);
        let x = self.x.clamp(bounds.x, bounds.right() - width as i32);
        let y = self.y.clamp(bounds.y, bounds.bottom() - height as i32);
        PxRect::new(x, y, width, height)
    }

    /// Same origin, size rounded down to even numbers (recording).
    pub const fn round_even(&self) -> PxRect {
        let s = self.size().round_even();
        PxRect::new(self.x, self.y, s.width, s.height)
    }

    pub fn translated(&self, dx: i32, dy: i32) -> PxRect {
        PxRect::new(self.x + dx, self.y + dy, self.width, self.height)
    }
}

/// Scale factor between logical (QML) and device (model) pixels of one output.
#[derive(Debug, Clone, Copy, PartialEq, Serialize, Deserialize)]
pub struct Scale(pub f64);

impl Default for Scale {
    fn default() -> Self {
        Scale(1.0)
    }
}

impl Scale {
    pub fn to_device(&self, logical: f64) -> i32 {
        (logical * self.0).round() as i32
    }

    pub fn to_logical(&self, device: i32) -> f64 {
        device as f64 / self.0
    }

    pub fn point_to_device(&self, x: f64, y: f64) -> PxPoint {
        PxPoint::new(self.to_device(x), self.to_device(y))
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn from_corners_any_order() {
        let r = PxRect::from_corners(PxPoint::new(50, 40), PxPoint::new(10, 20));
        assert_eq!(r, PxRect::new(10, 20, 40, 20));
    }

    #[test]
    fn round_even_rounds_down() {
        assert_eq!(PxSize::new(641, 479).round_even(), PxSize::new(640, 478));
        assert_eq!(PxSize::new(640, 480).round_even(), PxSize::new(640, 480));
    }

    #[test]
    fn scaled_rounds_each_coordinate() {
        assert_eq!(
            PxRect::new(10, -3, 101, 50).scaled(1.5),
            PxRect::new(15, -5, 152, 75)
        );
    }

    #[test]
    fn intersect_and_contains() {
        let a = PxRect::new(0, 0, 100, 100);
        let b = PxRect::new(50, 50, 100, 100);
        assert_eq!(a.intersect(&b), Some(PxRect::new(50, 50, 50, 50)));
        assert_eq!(a.intersect(&PxRect::new(100, 0, 10, 10)), None);
        assert!(a.contains(PxPoint::new(99, 99)));
        assert!(!a.contains(PxPoint::new(100, 99)));
        assert!(a.contains_rect(&PxRect::new(10, 10, 90, 90)));
    }

    #[test]
    fn clamp_into_keeps_size() {
        let screen = PxRect::new(0, 0, 1920, 1080);
        let r = PxRect::new(1800, -20, 200, 100).clamp_into(&screen);
        assert_eq!(r, PxRect::new(1720, 0, 200, 100));
        let huge = PxRect::new(-5, -5, 4000, 4000).clamp_into(&screen);
        assert_eq!(huge, screen);
    }

    #[test]
    fn scale_conversion() {
        let s = Scale(2.0);
        assert_eq!(s.to_device(10.4), 21);
        assert_eq!(s.to_logical(21), 10.5);
    }
}
