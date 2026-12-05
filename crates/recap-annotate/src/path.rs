//! Vector paths, shaped like `QPainterPath` so the Qt side can rebuild them one to one.
//! Filled paths use the even-odd rule (Qt's default), so a rectangle inside another cuts a
//! hole.

use crate::geom::{Pt, RectF};

/// Cubic-Bézier handle length for a quarter circle.
const KAPPA: f64 = 0.552_284_749_8;

#[derive(Debug, Clone, Copy, PartialEq)]
pub enum El {
    Move(Pt),
    Line(Pt),
    /// Control point, end point.
    Quad(Pt, Pt),
    /// Two control points, end point.
    Cubic(Pt, Pt, Pt),
    Close,
}

#[derive(Debug, Clone, PartialEq, Default)]
pub struct Path {
    pub els: Vec<El>,
}

impl Path {
    pub fn new() -> Self {
        Self::default()
    }

    pub fn move_to(&mut self, p: Pt) -> &mut Self {
        self.els.push(El::Move(p));
        self
    }
    pub fn line_to(&mut self, p: Pt) -> &mut Self {
        self.els.push(El::Line(p));
        self
    }
    pub fn quad_to(&mut self, c: Pt, p: Pt) -> &mut Self {
        self.els.push(El::Quad(c, p));
        self
    }
    pub fn cubic_to(&mut self, c1: Pt, c2: Pt, p: Pt) -> &mut Self {
        self.els.push(El::Cubic(c1, c2, p));
        self
    }
    pub fn close(&mut self) -> &mut Self {
        self.els.push(El::Close);
        self
    }

    pub fn is_empty(&self) -> bool {
        self.els.is_empty()
    }

    /// Append all sub-paths of `other`.
    pub fn extend(&mut self, other: &Path) -> &mut Self {
        self.els.extend_from_slice(&other.els);
        self
    }

    pub fn translated(&self, dx: f64, dy: f64) -> Path {
        let t = |p: Pt| p.offset(dx, dy);
        Path {
            els: self
                .els
                .iter()
                .map(|e| match *e {
                    El::Move(p) => El::Move(t(p)),
                    El::Line(p) => El::Line(t(p)),
                    El::Quad(c, p) => El::Quad(t(c), t(p)),
                    El::Cubic(a, b, p) => El::Cubic(t(a), t(b), t(p)),
                    El::Close => El::Close,
                })
                .collect(),
        }
    }

    pub fn line(a: Pt, b: Pt) -> Path {
        let mut p = Path::new();
        p.move_to(a).line_to(b);
        p
    }

    /// A closed polygon through `pts`.
    pub fn polygon(pts: &[Pt]) -> Path {
        let mut p = Path::new();
        if let Some((first, rest)) = pts.split_first() {
            p.move_to(*first);
            for q in rest {
                p.line_to(*q);
            }
            p.close();
        }
        p
    }

    /// A freehand stroke smoothed with quadratic curves through the midpoints, as the pen
    /// does in `annotate.js`.
    pub fn smooth(pts: &[Pt]) -> Path {
        let mut p = Path::new();
        let Some(&first) = pts.first() else { return p };
        p.move_to(first);
        for i in 1..pts.len().saturating_sub(1) {
            p.quad_to(pts[i], pts[i].mid(pts[i + 1]));
        }
        p.line_to(*pts.last().unwrap_or(&first));
        p
    }

    pub fn rect(r: RectF) -> Path {
        Path::polygon(&[
            Pt::new(r.x, r.y),
            Pt::new(r.right(), r.y),
            Pt::new(r.right(), r.bottom()),
            Pt::new(r.x, r.bottom()),
        ])
    }

    pub fn rounded_rect(r: RectF, radius: f64) -> Path {
        let rad = radius.min(r.w / 2.0).min(r.h / 2.0).max(0.0);
        if rad <= 0.0 {
            return Path::rect(r);
        }
        let k = rad * (1.0 - KAPPA);
        let (l, t, rt, b) = (r.x, r.y, r.right(), r.bottom());
        let mut p = Path::new();
        p.move_to(Pt::new(l + rad, t))
            .line_to(Pt::new(rt - rad, t))
            .cubic_to(Pt::new(rt - k, t), Pt::new(rt, t + k), Pt::new(rt, t + rad))
            .line_to(Pt::new(rt, b - rad))
            .cubic_to(Pt::new(rt, b - k), Pt::new(rt - k, b), Pt::new(rt - rad, b))
            .line_to(Pt::new(l + rad, b))
            .cubic_to(Pt::new(l + k, b), Pt::new(l, b - k), Pt::new(l, b - rad))
            .line_to(Pt::new(l, t + rad))
            .cubic_to(Pt::new(l, t + k), Pt::new(l + k, t), Pt::new(l + rad, t))
            .close();
        p
    }

    /// The ellipse inscribed in `r`.
    pub fn ellipse(r: RectF) -> Path {
        let (cx, cy) = (r.x + r.w / 2.0, r.y + r.h / 2.0);
        let (rx, ry) = (r.w / 2.0, r.h / 2.0);
        let (kx, ky) = (rx * KAPPA, ry * KAPPA);
        let mut p = Path::new();
        p.move_to(Pt::new(cx + rx, cy))
            .cubic_to(
                Pt::new(cx + rx, cy + ky),
                Pt::new(cx + kx, cy + ry),
                Pt::new(cx, cy + ry),
            )
            .cubic_to(
                Pt::new(cx - kx, cy + ry),
                Pt::new(cx - rx, cy + ky),
                Pt::new(cx - rx, cy),
            )
            .cubic_to(
                Pt::new(cx - rx, cy - ky),
                Pt::new(cx - kx, cy - ry),
                Pt::new(cx, cy - ry),
            )
            .cubic_to(
                Pt::new(cx + kx, cy - ry),
                Pt::new(cx + rx, cy - ky),
                Pt::new(cx + rx, cy),
            )
            .close();
        p
    }

    pub fn circle(c: Pt, r: f64) -> Path {
        Path::ellipse(RectF::new(c.x - r, c.y - r, 2.0 * r, 2.0 * r))
    }

    /// Flat encoding for the C++ side: an opcode then its coordinates.
    /// `0 x y` move, `1 x y` line, `2 cx cy x y` quad, `3 c1x c1y c2x c2y x y` cubic,
    /// `4` close.
    pub fn encode(&self) -> Vec<f64> {
        let mut out = Vec::with_capacity(self.els.len() * 5);
        for e in &self.els {
            match *e {
                El::Move(p) => out.extend([0.0, p.x, p.y]),
                El::Line(p) => out.extend([1.0, p.x, p.y]),
                El::Quad(c, p) => out.extend([2.0, c.x, c.y, p.x, p.y]),
                El::Cubic(a, b, p) => out.extend([3.0, a.x, a.y, b.x, b.y, p.x, p.y]),
                El::Close => out.push(4.0),
            }
        }
        out
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn smooth_uses_midpoints() {
        let pts = [Pt::new(0.0, 0.0), Pt::new(10.0, 0.0), Pt::new(10.0, 10.0)];
        let p = Path::smooth(&pts);
        assert_eq!(
            p.els,
            vec![
                El::Move(pts[0]),
                El::Quad(pts[1], Pt::new(10.0, 5.0)),
                El::Line(pts[2]),
            ]
        );
    }

    #[test]
    fn encode_layout() {
        let mut p = Path::line(Pt::new(1.0, 2.0), Pt::new(3.0, 4.0));
        p.close();
        assert_eq!(p.encode(), vec![0.0, 1.0, 2.0, 1.0, 3.0, 4.0, 4.0]);
    }

    #[test]
    fn rounded_rect_clamps_radius() {
        let p = Path::rounded_rect(RectF::new(0.0, 0.0, 4.0, 100.0), 10.0);
        // Radius clamps to 2: the first point sits 2 px in from the left.
        assert_eq!(p.els[0], El::Move(Pt::new(2.0, 0.0)));
    }
}
