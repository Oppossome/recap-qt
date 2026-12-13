//! The live preview: everything captured so far, shrunk, with gaps and the current
//! position drawn in (FEATURES › 09 › Live preview).

use super::*;

impl Stitcher {
    /// Everything captured so far, shrunk to fit `max`, for the live preview: gaps as red
    /// dashed bands, parts that will be left out dimmed, and a purple frame around what the
    /// region shows now (FEATURES › 09 › Live preview).
    pub fn preview(&self, max: PxSize) -> Frame {
        let w = self.size.width.max(1);
        let gapless = match self.fixed {
            None => self.first.len() as u32,
            Some((top, bottom)) => {
                top + bottom + self.segments.iter().map(Segment::len).sum::<u32>()
            }
        };
        let k0 = fit(w, gapless, max);
        let gap_rows = if self.segments.len() > 1 {
            (14.0 / k0).ceil() as u32
        } else {
            0
        };
        let c = self.composite(gap_rows);
        let total = c.rows.len().max(1) as u32;
        let k = fit(w, total, max);
        let ow = ((w as f64 * k).round() as u32).max(1);
        let oh = ((total as f64 * k).round() as u32).max(1);
        let mut out = vec![0u8; (ow * oh * 4) as usize];
        let gap_fill = blend([13, 14, 18], RED, 0.22);
        // Source byte offset of each output column.
        let cols: Vec<usize> = (0..ow as usize)
            .map(|ox| (((ox as f64 + 0.5) / k) as usize).min(w as usize - 1) * 4)
            .collect();
        for oy in 0..oh {
            let sy = (((oy as f64 + 0.5) / k) as usize).min(c.rows.len().saturating_sub(1));
            let line = &mut out[(oy * ow * 4) as usize..((oy + 1) * ow * 4) as usize];
            match c.rows.get(sy) {
                Some(Src::Row(row, dim)) => {
                    for (px, &sx) in line.as_chunks_mut::<4>().0.iter_mut().zip(&cols) {
                        let mut rgb = [row[sx], row[sx + 1], row[sx + 2]];
                        if *dim {
                            rgb = blend(rgb, [13, 14, 18], 0.55);
                        }
                        *px = [rgb[0], rgb[1], rgb[2], 255];
                    }
                }
                Some(Src::Gap) | None => {
                    for px in line.as_chunks_mut::<4>().0 {
                        px.copy_from_slice(&[gap_fill[0], gap_fill[1], gap_fill[2], 255]);
                    }
                }
            }
        }
        let mut canvas = Canvas {
            data: &mut out,
            width: ow,
            height: oh,
        };
        let to_out = |r: usize| (r as f64 * k).round() as i64;
        for &(a, b) in &c.gaps {
            canvas.dashed_rect(to_out(a), to_out(b), RED);
        }
        if let Some((a, b)) = c.frame {
            canvas.frame(to_out(a), to_out(b), PURPLE);
        }
        Frame::new(PxSize::new(ow, oh), out).expect("sized above")
    }

    /// Every row in preview order, with `gap_rows` between parts.
    fn composite(&self, gap_rows: u32) -> Composite<'_> {
        let mut c = Composite {
            rows: Vec::new(),
            gaps: Vec::new(),
            frame: None,
        };
        let Some((top, bottom)) = self.fixed else {
            c.rows.extend(self.first.iter().map(|r| Src::Row(r, false)));
            c.frame = Some((0, self.first.len()));
            return c;
        };
        let h = self.first.len();
        c.rows.extend(
            self.first[..top as usize]
                .iter()
                .map(|r| Src::Row(r, false)),
        );
        for (i, seg) in self.segments.iter().enumerate() {
            if i > 0 {
                let at = c.rows.len();
                c.rows.extend((0..gap_rows).map(|_| Src::Gap));
                c.gaps.push((at, c.rows.len()));
            }
            let at = c.rows.len();
            let dim = seg.id != self.start;
            c.rows.extend(seg.rows.iter().map(|r| Src::Row(r, dim)));
            if seg.id == self.current {
                let band = h - top as usize - bottom as usize;
                let start = at as i64 + (self.offset - seg.top);
                let start = start.max(0) as usize;
                c.frame = Some((start, (start + band).min(c.rows.len())));
            }
        }
        c.rows.extend(
            self.first[h - bottom as usize..]
                .iter()
                .map(|r| Src::Row(r, false)),
        );
        c
    }
}

/// Scale that fits `w × h` into `max`, never above 1.
fn fit(w: u32, h: u32, max: PxSize) -> f64 {
    (max.width as f64 / w.max(1) as f64)
        .min(max.height as f64 / h.max(1) as f64)
        .min(1.0)
}

pub(crate) const RED: [u8; 3] = [0xff, 0x4d, 0x5e];
pub(crate) const PURPLE: [u8; 3] = [0xa9, 0x9d, 0xff];

/// `a` covered by `b` at opacity `t`.
fn blend(a: [u8; 3], b: [u8; 3], t: f64) -> [u8; 3] {
    let m = |a: u8, b: u8| (a as f64 * (1.0 - t) + b as f64 * t).round() as u8;
    [m(a[0], b[0]), m(a[1], b[1]), m(a[2], b[2])]
}

enum Src<'a> {
    /// A row, and whether it is dimmed (a part that will be left out).
    Row(&'a [u8], bool),
    Gap,
}

struct Composite<'a> {
    rows: Vec<Src<'a>>,
    /// Gap bands, as row ranges.
    gaps: Vec<(usize, usize)>,
    /// The rows the region shows now.
    frame: Option<(usize, usize)>,
}

/// The preview's pixels, for drawing outlines.
struct Canvas<'a> {
    data: &'a mut [u8],
    width: u32,
    height: u32,
}

impl Canvas<'_> {
    fn put(&mut self, x: i64, y: i64, rgb: [u8; 3]) {
        if x < 0 || y < 0 || x >= self.width as i64 || y >= self.height as i64 {
            return;
        }
        let i = ((y as u32 * self.width + x as u32) * 4) as usize;
        self.data[i..i + 4].copy_from_slice(&[rgb[0], rgb[1], rgb[2], 255]);
    }

    /// A full-width band from row `y0` to `y1` (exclusive), outlined with 2 px dashes.
    fn dashed_rect(&mut self, y0: i64, y1: i64, rgb: [u8; 3]) {
        let w = self.width as i64;
        let on = |t: i64| t.rem_euclid(9) < 5;
        for x in 0..w {
            if on(x) {
                for t in 0..2 {
                    self.put(x, y0 + t, rgb);
                    self.put(x, y1 - 1 - t, rgb);
                }
            }
        }
        for y in y0..y1 {
            if on(y - y0) {
                for t in 0..2 {
                    self.put(t, y, rgb);
                    self.put(w - 1 - t, y, rgb);
                }
            }
        }
    }

    /// A 2 px outline around rows `y0..y1`, the full width.
    fn frame(&mut self, y0: i64, y1: i64, rgb: [u8; 3]) {
        let w = self.width as i64;
        let y1 = y1.max(y0 + 4);
        for x in 0..w {
            for t in 0..2 {
                self.put(x, y0 + t, rgb);
                self.put(x, y1 - 1 - t, rgb);
            }
        }
        for y in y0..y1 {
            for t in 0..2 {
                self.put(t, y, rgb);
                self.put(w - 1 - t, y, rgb);
            }
        }
    }
}
