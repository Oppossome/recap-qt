//! Colours as straight (non-premultiplied) RGBA8.

/// A colour. `a` is opacity, 255 = opaque.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default)]
pub struct Rgba {
    pub r: u8,
    pub g: u8,
    pub b: u8,
    pub a: u8,
}

impl Rgba {
    pub const WHITE: Rgba = Rgba::rgb(255, 255, 255);
    pub const BLACK: Rgba = Rgba::rgb(0, 0, 0);
    /// The palette's near-black, also the dark text colour on light step circles.
    pub const NEAR_BLACK: Rgba = Rgba::rgb(0x11, 0x13, 0x18);
    /// Selection outline (`#a99dff`, `--accent-2`).
    pub const ACCENT_2: Rgba = Rgba::rgb(0xa9, 0x9d, 0xff);

    pub const fn rgb(r: u8, g: u8, b: u8) -> Self {
        Self { r, g, b, a: 255 }
    }

    pub const fn new(r: u8, g: u8, b: u8, a: u8) -> Self {
        Self { r, g, b, a }
    }

    /// `#rrggbb` or `#rrggbbaa`, `#` optional, any case.
    pub fn parse_hex(s: &str) -> Option<Self> {
        let s = s.trim().trim_start_matches('#');
        if !s.is_ascii() || !(s.len() == 6 || s.len() == 8) {
            return None;
        }
        let byte = |i: usize| u8::from_str_radix(&s[i..i + 2], 16).ok();
        Some(Self {
            r: byte(0)?,
            g: byte(2)?,
            b: byte(4)?,
            a: if s.len() == 8 { byte(6)? } else { 255 },
        })
    }

    /// `#rrggbb`, lower case. Alpha is dropped.
    pub fn to_hex(self) -> String {
        format!("#{:02x}{:02x}{:02x}", self.r, self.g, self.b)
    }

    /// The same colour with its opacity multiplied by `f` (0–1).
    pub fn fade(self, f: f64) -> Self {
        Self {
            a: (self.a as f64 * f.clamp(0.0, 1.0)).round() as u8,
            ..self
        }
    }

    /// Black at opacity `f`, for shadows.
    pub fn shadow(f: f64) -> Self {
        Rgba::BLACK.fade(f)
    }

    /// `0xAARRGGBB`, as Qt's `QRgb`.
    pub const fn argb(self) -> u32 {
        (self.a as u32) << 24 | (self.r as u32) << 16 | (self.g as u32) << 8 | self.b as u32
    }

    /// Text colour that reads on this background: near-black on light colours, white
    /// otherwise (step counter numbers).
    pub fn contrast_text(self) -> Rgba {
        let l = 0.299 * self.r as f64 + 0.587 * self.g as f64 + 0.114 * self.b as f64;
        if l > 165.0 {
            Rgba::NEAR_BLACK
        } else {
            Rgba::WHITE
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hex_round_trip() {
        let c = Rgba::parse_hex("#FF4D5E").unwrap();
        assert_eq!(c, Rgba::rgb(0xff, 0x4d, 0x5e));
        assert_eq!(c.to_hex(), "#ff4d5e");
        assert_eq!(Rgba::parse_hex("11131880").unwrap().a, 0x80);
        assert!(Rgba::parse_hex("#fff").is_none());
        assert!(Rgba::parse_hex("#gggggg").is_none());
        assert!(Rgba::parse_hex("#ffé000").is_none());
    }

    #[test]
    fn contrast_follows_luminance() {
        assert_eq!(
            Rgba::rgb(0xff, 0xd2, 0x3f).contrast_text(),
            Rgba::NEAR_BLACK
        );
        assert_eq!(Rgba::WHITE.contrast_text(), Rgba::NEAR_BLACK);
        assert_eq!(Rgba::rgb(0xff, 0x4d, 0x5e).contrast_text(), Rgba::WHITE);
        assert_eq!(Rgba::NEAR_BLACK.contrast_text(), Rgba::WHITE);
    }

    #[test]
    fn argb_layout() {
        assert_eq!(Rgba::new(1, 2, 3, 4).argb(), 0x04010203);
        assert_eq!(Rgba::WHITE.fade(0.5).a, 128);
    }
}
