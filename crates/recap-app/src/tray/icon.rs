//! The tray icon's pixels: the Recap mark (`.logo` in shared.css, `Logo.qml`) drawn in
//! Rust, so the D-Bus side can build it without the GUI thread. While recording, a red dot
//! sits on its bottom-right corner.

/// `(width, height, ARGB32 bytes in network order)`, as StatusNotifierItem wants it.
#[cfg_attr(windows, allow(dead_code))]
pub type Pixmap = (i32, i32, Vec<u8>);

/// Panels pick the closest size.
#[cfg_attr(windows, allow(dead_code))]
const SIZES: [u32; 4] = [16, 22, 32, 48];

/// `conic-gradient(from 210deg, …)` stops of the mark.
const STOPS: [(f64, [u8; 3]); 6] = [
    (0.0, [0x7c, 0x6c, 0xff]),
    (0.2, [0xff, 0x6b, 0x9a]),
    (0.4, [0xff, 0xb0, 0x2e]),
    (0.6, [0x3d, 0xdc, 0x97]),
    (0.8, [0x3f, 0xa7, 0xff]),
    (1.0, [0x7c, 0x6c, 0xff]),
];
const RED: [u8; 3] = [0xff, 0x4d, 0x5e];

// Geometry in the mark's own 22-unit box.
const BOX: f64 = 22.0;
const CORNER: f64 = 7.0;
const HOLE: f64 = 5.0;
const DOT_CENTRE: f64 = 17.0;
const DOT: f64 = 4.5;
/// Clear gap around the dot, so it reads on top of the gradient.
const DOT_GAP: f64 = 6.0;

/// Samples per pixel along each axis (anti-aliasing).
const SS: u32 = 4;

/// Every size StatusNotifierItem hosts may want.
#[cfg_attr(windows, allow(dead_code))]
pub fn pixmaps(recording: bool) -> Vec<Pixmap> {
    SIZES
        .iter()
        .map(|&s| (s as i32, s as i32, render(s, recording)))
        .collect()
}

/// One `size`×`size` icon, ARGB32 big-endian, not premultiplied.
pub fn render(size: u32, recording: bool) -> Vec<u8> {
    let unit = BOX / size as f64;
    let mut out = Vec::with_capacity((size * size * 4) as usize);
    for py in 0..size {
        for px in 0..size {
            let mut sum = [0.0f64; 3];
            let mut covered = 0u32;
            for sy in 0..SS {
                for sx in 0..SS {
                    let x = (px as f64 + (sx as f64 + 0.5) / SS as f64) * unit;
                    let y = (py as f64 + (sy as f64 + 0.5) / SS as f64) * unit;
                    if let Some(c) = sample(x, y, recording) {
                        covered += 1;
                        for i in 0..3 {
                            sum[i] += c[i] as f64;
                        }
                    }
                }
            }
            if covered == 0 {
                out.extend_from_slice(&[0, 0, 0, 0]);
                continue;
            }
            let n = covered as f64;
            let alpha = (covered * 255 / (SS * SS)) as u8;
            out.push(alpha);
            out.extend(sum.iter().map(|c| (c / n).round() as u8));
        }
    }
    out
}

/// The colour at a point of the 22-unit box, or `None` where it is transparent.
fn sample(x: f64, y: f64, recording: bool) -> Option<[u8; 3]> {
    if recording {
        let d = (x - DOT_CENTRE).hypot(y - DOT_CENTRE);
        if d <= DOT {
            return Some(RED);
        }
        if d <= DOT_GAP {
            return None;
        }
    }
    let c = BOX / 2.0;
    if !in_rounded_box(x, y) || (x - c).hypot(y - c) <= HOLE {
        return None;
    }
    Some(gradient(x - c, y - c))
}

fn in_rounded_box(x: f64, y: f64) -> bool {
    if !(0.0..=BOX).contains(&x) || !(0.0..=BOX).contains(&y) {
        return false;
    }
    let cx = x.clamp(CORNER, BOX - CORNER);
    let cy = y.clamp(CORNER, BOX - CORNER);
    (x - cx).hypot(y - cy) <= CORNER
}

/// CSS conic gradient: 0° is up, angles grow clockwise, the first stop sits at 210°.
fn gradient(dx: f64, dy: f64) -> [u8; 3] {
    let angle = dx.atan2(-dy).to_degrees();
    let t = (angle - 210.0).rem_euclid(360.0) / 360.0;
    let i = STOPS
        .windows(2)
        .position(|w| t <= w[1].0)
        .unwrap_or(STOPS.len() - 2);
    let ((t0, a), (t1, b)) = (STOPS[i], STOPS[i + 1]);
    let f = ((t - t0) / (t1 - t0)).clamp(0.0, 1.0);
    std::array::from_fn(|k| (a[k] as f64 + (b[k] as f64 - a[k] as f64) * f).round() as u8)
}

#[cfg(test)]
mod tests {
    use super::*;

    fn pixel(img: &[u8], size: u32, x: u32, y: u32) -> [u8; 4] {
        let i = ((y * size + x) * 4) as usize;
        [img[i], img[i + 1], img[i + 2], img[i + 3]]
    }

    #[test]
    fn every_size_is_square_argb() {
        for (w, h, bytes) in pixmaps(false) {
            assert_eq!(w, h);
            assert_eq!(bytes.len(), (w * h * 4) as usize);
        }
    }

    #[test]
    fn hole_and_corners_are_transparent_ring_is_opaque() {
        let img = render(22, false);
        assert_eq!(pixel(&img, 22, 11, 11)[0], 0, "hole");
        assert_eq!(pixel(&img, 22, 0, 0)[0], 0, "rounded corner");
        assert_eq!(pixel(&img, 22, 11, 2)[0], 255, "ring");
    }

    #[test]
    fn gradient_starts_purple_at_210_degrees() {
        // 210° clockwise from up: down and to the left (y grows downwards).
        assert_eq!(gradient(-0.5, 0.866), STOPS[0].1);
    }

    #[test]
    fn recording_adds_a_red_dot() {
        let still = render(22, false);
        let rec = render(22, true);
        assert_eq!(pixel(&rec, 22, 17, 17), [255, RED[0], RED[1], RED[2]]);
        assert_ne!(pixel(&still, 22, 17, 17), pixel(&rec, 22, 17, 17));
        // The rest of the mark is unchanged.
        assert_eq!(pixel(&still, 22, 4, 11), pixel(&rec, 22, 4, 11));
    }
}
