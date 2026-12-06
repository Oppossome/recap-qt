//! Beautify for the image editor (FEATURES › 03 › Beautify panel): the maths only.
//!
//! The image sits centred on a gradient background with padding, rounded corners and a
//! soft shadow; the canvas can be widened (never cropped) to an aspect ratio. Sizes scale
//! with the image (`k = max(1, longest side / 1000)`), so a 4K screenshot looks like a
//! 1080p one. Drawing happens in the app (QPainter); the shadow is blurred here because
//! QPainter cannot blur.

use recap_core::{Frame, PxSize};

/// Two-colour gradient presets (`GRADS` in the mockup), `#rrggbb`.
pub const PRESETS: [[&str; 2]; 12] = [
    ["#7f53ac", "#647dee"],
    ["#ff7e5f", "#feb47b"],
    ["#2193b0", "#6dd5ed"],
    ["#11998e", "#38ef7d"],
    ["#f857a6", "#ff5858"],
    ["#fc466b", "#3f5efb"],
    ["#e0c3fc", "#8ec5fc"],
    ["#f7971e", "#ffd200"],
    ["#a18cd1", "#fbc2eb"],
    ["#0f2027", "#2c5364"],
    ["#ffecd2", "#fcb69f"],
    ["#434343", "#0a0a0a"],
];

pub const PADDING_MAX: f64 = 160.0;
pub const RADIUS_MAX: f64 = 40.0;
pub const SHADOW_MAX: f64 = 100.0;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default)]
pub enum Aspect {
    #[default]
    Auto,
    Wide,     // 16:9
    Classic,  // 4:3
    Square,   // 1:1
    Portrait, // 9:16
}

impl Aspect {
    pub const ALL: [Aspect; 5] = [
        Aspect::Auto,
        Aspect::Wide,
        Aspect::Classic,
        Aspect::Square,
        Aspect::Portrait,
    ];

    /// `auto`, `16:9`, `4:3`, `1:1`, `9:16`.
    pub fn id(self) -> &'static str {
        match self {
            Aspect::Auto => "auto",
            Aspect::Wide => "16:9",
            Aspect::Classic => "4:3",
            Aspect::Square => "1:1",
            Aspect::Portrait => "9:16",
        }
    }

    pub fn from_id(id: &str) -> Option<Aspect> {
        Aspect::ALL.into_iter().find(|a| a.id() == id)
    }

    /// Width / height, or `None` for Auto.
    pub fn ratio(self) -> Option<f64> {
        match self {
            Aspect::Auto => None,
            Aspect::Wide => Some(16.0 / 9.0),
            Aspect::Classic => Some(4.0 / 3.0),
            Aspect::Square => Some(1.0),
            Aspect::Portrait => Some(9.0 / 16.0),
        }
    }
}

/// The Beautify panel's settings.
#[derive(Debug, Clone, PartialEq)]
pub struct Beautify {
    pub enabled: bool,
    /// Gradient start and end, `#rrggbb`.
    pub colours: [String; 2],
    /// Degrees, CSS convention: 0 = bottom to top, 90 = left to right.
    pub angle: f64,
    /// 0–160, before scaling by `k`.
    pub padding: f64,
    /// Corner radius 0–40, before scaling by `k`.
    pub radius: f64,
    /// 0–100: blur, offset and opacity all follow it.
    pub shadow: f64,
    pub aspect: Aspect,
}

impl Default for Beautify {
    fn default() -> Self {
        Self {
            enabled: true,
            colours: PRESETS[0].map(String::from),
            angle: 135.0,
            padding: 64.0,
            radius: 12.0,
            shadow: 55.0,
            aspect: Aspect::Auto,
        }
    }
}

impl Beautify {
    /// The preset whose colours are in use, if any.
    pub fn preset(&self) -> Option<usize> {
        PRESETS.iter().position(|p| {
            p[0].eq_ignore_ascii_case(&self.colours[0])
                && p[1].eq_ignore_ascii_case(&self.colours[1])
        })
    }
}

/// A rectangle in output pixels (fractions allowed).
#[derive(Debug, Clone, Copy, PartialEq, Default)]
pub struct Rect {
    pub x: f64,
    pub y: f64,
    pub w: f64,
    pub h: f64,
}

/// The shadow under the image, in output pixels.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Shadow {
    /// Blur radius (CSS `blur`, roughly twice the Gaussian sigma).
    pub blur: f64,
    pub offset_y: f64,
    /// 0–1.
    pub opacity: f64,
}

/// Where everything goes, in output pixels at 1× scale.
#[derive(Debug, Clone, Copy, PartialEq)]
pub struct Layout {
    pub canvas: PxSize,
    /// The image, centred.
    pub image: Rect,
    pub radius: f64,
    pub shadow: Option<Shadow>,
    /// Gradient line from start colour to end colour; `None` when Beautify is off.
    pub gradient: Option<((f64, f64), (f64, f64))>,
}

/// Size multiplier for an image: 1 up to 1000 px on the longest side, then proportional.
pub fn unit(image: PxSize) -> f64 {
    (image.longest() as f64 / 1000.0).max(1.0)
}

pub fn layout(image: PxSize, b: &Beautify) -> Layout {
    let (iw, ih) = (image.width as f64, image.height as f64);
    if !b.enabled {
        return Layout {
            canvas: image,
            image: Rect {
                x: 0.0,
                y: 0.0,
                w: iw,
                h: ih,
            },
            radius: 0.0,
            shadow: None,
            gradient: None,
        };
    }
    let k = unit(image);
    let pad = b.padding.clamp(0.0, PADDING_MAX) * k;
    let (mut w, mut h) = (iw + pad * 2.0, ih + pad * 2.0);
    // Enlarge (never crop) to the aspect ratio.
    if let Some(r) = b.aspect.ratio() {
        if w / h < r {
            w = h * r;
        } else {
            h = w / r;
        }
    }
    let (w, h) = (w.round(), h.round());
    let canvas = PxSize::new(w as u32, h as u32);
    let image_rect = Rect {
        x: (w - iw) / 2.0,
        y: (h - ih) / 2.0,
        w: iw,
        h: ih,
    };
    let s = b.shadow.clamp(0.0, SHADOW_MAX);
    let shadow = (s > 0.0).then_some(Shadow {
        blur: s * 1.2 * k,
        offset_y: s * 0.3 * k,
        opacity: 0.12 + s * 0.005,
    });
    Layout {
        canvas,
        image: image_rect,
        radius: b.radius.clamp(0.0, RADIUS_MAX) * k,
        shadow,
        gradient: Some(gradient_line(w, h, b.angle)),
    }
}

/// The CSS `linear-gradient(<angle>deg, …)` line across a `w × h` box: through the centre,
/// long enough that the corners get the end colours.
pub fn gradient_line(w: f64, h: f64, angle_deg: f64) -> ((f64, f64), (f64, f64)) {
    let a = angle_deg.to_radians();
    let (dx, dy) = (a.sin(), -a.cos());
    let len = (w * dx).abs() + (h * dy).abs();
    let (cx, cy) = (w / 2.0, h / 2.0);
    (
        (cx - dx * len / 2.0, cy - dy * len / 2.0),
        (cx + dx * len / 2.0, cy + dy * len / 2.0),
    )
}

/// The shadow as an image: black with the blurred alpha of a rounded rectangle, ready to
/// draw at `origin`. Everything is computed at `scale` (preview zoom, or the export scale)
/// so the blur matches what is shown. Returns `None` without a shadow.
pub fn shadow_image(l: &Layout, scale: f64) -> Option<(Frame, (f64, f64))> {
    let sh = l.shadow?;
    let scale = scale.max(0.01);
    // A CSS blur radius b looks like a Gaussian with sigma ≈ b / 2; three box blurs of
    // width ≈ sigma * sqrt(3) approximate it.
    let sigma = sh.blur * scale / 2.0;
    let box_r = ((sigma * 3f64.sqrt()) / 2.0).round().max(0.0) as usize;
    let margin = (box_r * 3 + 2) as f64;
    let (iw, ih) = (l.image.w * scale, l.image.h * scale);
    let w = (iw + margin * 2.0).ceil() as usize;
    let h = (ih + margin * 2.0).ceil() as usize;
    if w == 0 || h == 0 {
        return None;
    }
    let mut alpha = rounded_rect_mask(w, h, margin, margin, iw, ih, l.radius * scale);
    for _ in 0..3 {
        box_blur(&mut alpha, w, h, box_r);
    }
    let opacity = sh.opacity.clamp(0.0, 1.0);
    let mut rgba = vec![0u8; w * h * 4];
    for (px, a) in rgba.as_chunks_mut::<4>().0.iter_mut().zip(&alpha) {
        px[3] = (*a as f64 * opacity * 255.0).round().clamp(0.0, 255.0) as u8;
    }
    let frame = Frame::new(PxSize::new(w as u32, h as u32), rgba).ok()?;
    let origin = (
        l.image.x * scale - margin,
        (l.image.y + sh.offset_y) * scale - margin,
    );
    Some((frame, origin))
}

/// Coverage (0–1) of a rounded rectangle, anti-aliased by one pixel.
fn rounded_rect_mask(w: usize, h: usize, x: f64, y: f64, rw: f64, rh: f64, r: f64) -> Vec<f32> {
    let r = r.min(rw / 2.0).min(rh / 2.0).max(0.0);
    let mut out = vec![0f32; w * h];
    for py in 0..h {
        let cy = py as f64 + 0.5;
        for px in 0..w {
            let cx = px as f64 + 0.5;
            // Signed distance to the rounded rectangle.
            let qx = (cx - (x + rw / 2.0)).abs() - (rw / 2.0 - r);
            let qy = (cy - (y + rh / 2.0)).abs() - (rh / 2.0 - r);
            let outside = qx.max(0.0).hypot(qy.max(0.0));
            let d = outside + qx.max(qy).min(0.0) - r;
            out[py * w + px] = (0.5 - d).clamp(0.0, 1.0) as f32;
        }
    }
    out
}

/// One horizontal and one vertical box blur of radius `r`, edges clamped to zero.
fn box_blur(v: &mut [f32], w: usize, h: usize, r: usize) {
    if r == 0 {
        return;
    }
    let mut tmp = vec![0f32; v.len()];
    let norm = 1.0 / (2 * r + 1) as f32;
    for y in 0..h {
        let row = &v[y * w..(y + 1) * w];
        let mut sum: f32 = row.iter().take(r + 1).sum();
        for x in 0..w {
            tmp[y * w + x] = sum * norm;
            if x + r + 1 < w {
                sum += row[x + r + 1];
            }
            if x >= r {
                sum -= row[x - r];
            }
        }
    }
    for x in 0..w {
        let mut sum: f32 = (0..=r.min(h - 1)).map(|y| tmp[y * w + x]).sum();
        for y in 0..h {
            v[y * w + x] = sum * norm;
            if y + r + 1 < h {
                sum += tmp[(y + r + 1) * w + x];
            }
            if y >= r {
                sum -= tmp[(y - r) * w + x];
            }
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn off_is_the_plain_image() {
        let b = Beautify {
            enabled: false,
            ..Beautify::default()
        };
        let l = layout(PxSize::new(800, 600), &b);
        assert_eq!(l.canvas, PxSize::new(800, 600));
        assert!(l.shadow.is_none() && l.gradient.is_none());
    }

    #[test]
    fn padding_and_centre() {
        let l = layout(PxSize::new(800, 600), &Beautify::default());
        let (pad_x, pad_y) = (l.image.x, l.image.y);
        assert!(pad_x > 0.0);
        assert_eq!(pad_x, pad_y, "the same padding on every side");
        assert_eq!(l.canvas.width as f64, 800.0 + 2.0 * pad_x);
        assert_eq!(l.canvas.height as f64, 600.0 + 2.0 * pad_y);
    }

    #[test]
    fn sizes_scale_with_large_images() {
        let small = layout(PxSize::new(1000, 250), &Beautify::default());
        let large = layout(PxSize::new(4000, 1000), &Beautify::default());
        assert_eq!(large.image.x, 4.0 * small.image.x, "padding");
        assert_eq!(large.radius, 4.0 * small.radius);
        let (s, l) = (small.shadow.unwrap(), large.shadow.unwrap());
        assert!((l.blur - 4.0 * s.blur).abs() < 1e-9);
    }

    #[test]
    fn aspect_enlarges_never_crops() {
        let mut b = Beautify {
            padding: 0.0,
            aspect: Aspect::Wide,
            ..Beautify::default()
        };
        let l = layout(PxSize::new(800, 800), &b);
        assert_eq!(l.canvas, PxSize::new(1422, 800));
        b.aspect = Aspect::Portrait;
        let l = layout(PxSize::new(800, 800), &b);
        assert_eq!(l.canvas, PxSize::new(800, 1422));
        assert_eq!(l.image.y, 311.0);
    }

    #[test]
    fn gradient_line_matches_css() {
        // 90deg: left to right across the full width.
        let ((x0, y0), (x1, y1)) = gradient_line(200.0, 100.0, 90.0);
        assert!((x0 - 0.0).abs() < 1e-9 && (x1 - 200.0).abs() < 1e-9);
        assert!((y0 - 50.0).abs() < 1e-9 && (y1 - 50.0).abs() < 1e-9);
        // 0deg: bottom to top.
        let ((_, y0), (_, y1)) = gradient_line(200.0, 100.0, 0.0);
        assert!((y0 - 100.0).abs() < 1e-9 && y1.abs() < 1e-9);
    }

    #[test]
    fn presets_are_recognised() {
        let mut b = Beautify::default();
        assert_eq!(b.preset(), Some(0));
        b.colours = ["#ffffff".into(), "#000000".into()];
        assert_eq!(b.preset(), None);
        assert_eq!(Aspect::from_id("9:16"), Some(Aspect::Portrait));
    }

    #[test]
    fn shadow_is_soft_and_offset() {
        let l = layout(PxSize::new(600, 400), &Beautify::default());
        let (f, (ox, oy)) = shadow_image(&l, 1.0).unwrap();
        let alpha = |x: u32, y: u32| {
            f.pixel(recap_core::PxPoint::new(x as i32, y as i32))
                .unwrap()[3]
        };
        let (w, h) = (f.width(), f.height());
        // Dark in the middle, fading to nothing at the edges.
        let mid = alpha(w / 2, h / 2);
        assert!(mid > 100, "centre alpha {mid}");
        assert_eq!(alpha(0, 0), 0);
        assert_eq!(alpha(w - 1, h - 1), 0);
        // Pushed down by the offset.
        assert!(oy - ox > 0.0);
        // Peak opacity follows the slider.
        let stronger = Beautify {
            shadow: Beautify::default().shadow * 1.5,
            ..Beautify::default()
        };
        let (f2, _) = shadow_image(&layout(PxSize::new(600, 400), &stronger), 1.0).unwrap();
        let mid2 = f2
            .pixel(recap_core::PxPoint::new(
                f2.width() as i32 / 2,
                f2.height() as i32 / 2,
            ))
            .unwrap()[3];
        assert!(mid2 > mid, "{mid2} > {mid}");
    }

    #[test]
    fn no_shadow_at_zero() {
        let b = Beautify {
            shadow: 0.0,
            ..Beautify::default()
        };
        assert!(shadow_image(&layout(PxSize::new(10, 10), &b), 1.0).is_none());
    }

    #[test]
    fn box_blur_keeps_mass() {
        let (w, h) = (21, 21);
        let mut v = vec![0f32; w * h];
        v[10 * w + 10] = 1.0;
        box_blur(&mut v, w, h, 2);
        let total: f32 = v.iter().sum();
        assert!((total - 1.0).abs() < 1e-5);
        assert!((v[10 * w + 10] - 1.0 / 25.0).abs() < 1e-6);
    }
}
