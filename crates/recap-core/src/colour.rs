//! Colour values as Pick colour shows and copies them (FEATURES › 01 › Pick colour), in the
//! format chosen in Settings › Text & colour.

use crate::settings::ColourFormat;

/// `#3FA7FF`, `rgb(63, 167, 255)` or `hsl(207, 100%, 62%)`.
pub fn format_colour(rgb: [u8; 3], format: ColourFormat) -> String {
    let [r, g, b] = rgb;
    match format {
        ColourFormat::Hex => format!("#{r:02X}{g:02X}{b:02X}"),
        ColourFormat::Rgb => format!("rgb({r}, {g}, {b})"),
        ColourFormat::Hsl => {
            let (h, s, l) = hsl(rgb);
            format!(
                "hsl({}, {}%, {}%)",
                h.round() as i32,
                (s * 100.0).round() as i32,
                (l * 100.0).round() as i32
            )
        }
    }
}

/// Hue in degrees, saturation and lightness 0–1.
pub fn hsl([r, g, b]: [u8; 3]) -> (f64, f64, f64) {
    let (r, g, b) = (r as f64 / 255.0, g as f64 / 255.0, b as f64 / 255.0);
    let max = r.max(g).max(b);
    let min = r.min(g).min(b);
    let l = (max + min) / 2.0;
    if max == min {
        return (0.0, 0.0, l);
    }
    let d = max - min;
    let s = if l > 0.5 {
        d / (2.0 - max - min)
    } else {
        d / (max + min)
    };
    let h = if max == r {
        (g - b) / d + if g < b { 6.0 } else { 0.0 }
    } else if max == g {
        (b - r) / d + 2.0
    } else {
        (r - g) / d + 4.0
    };
    (h * 60.0, s, l)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn formats() {
        let c = [0x3f, 0xa7, 0xff];
        assert_eq!(format_colour(c, ColourFormat::Hex), "#3FA7FF");
        assert_eq!(format_colour(c, ColourFormat::Rgb), "rgb(63, 167, 255)");
        assert_eq!(format_colour(c, ColourFormat::Hsl), "hsl(208, 100%, 62%)");
    }

    #[test]
    fn greys_and_primaries() {
        assert_eq!(
            format_colour([128, 128, 128], ColourFormat::Hsl),
            "hsl(0, 0%, 50%)"
        );
        assert_eq!(
            format_colour([255, 0, 0], ColourFormat::Hsl),
            "hsl(0, 100%, 50%)"
        );
        assert_eq!(
            format_colour([0, 255, 0], ColourFormat::Hsl),
            "hsl(120, 100%, 50%)"
        );
        assert_eq!(
            format_colour([0, 0, 255], ColourFormat::Hsl),
            "hsl(240, 100%, 50%)"
        );
        assert_eq!(
            format_colour([255, 0, 255], ColourFormat::Hsl),
            "hsl(300, 100%, 50%)"
        );
    }
}
