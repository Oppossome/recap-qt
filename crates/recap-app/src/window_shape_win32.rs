//! Where Recap's overlay windows take clicks and what they draw, on Windows. A window has
//! no input region of its own here: it takes clicks wherever it is not cut away
//! (docs/03-windows §05).

use cxx_qt_lib::QString;

use crate::bridge::native::ffi;

/// No input regions on Windows: the recording overlay is cut down to what it draws.
pub const INPUT_REGIONS: bool = false;

/// Only this rectangle of the window takes pointer input (logical px); an empty one means
/// the whole window again. Cuts the window down to it, so the rest also stops drawing.
pub fn set_input_region(object_name: &QString, x: i32, y: i32, w: i32, h: i32) {
    ffi::set_input_region(object_name, x, y, w, h);
}

/// Let pointer input and drops through the window (drag-out from History) or not.
pub fn set_input_passthrough(object_name: &QString, passthrough: bool) {
    ffi::set_input_passthrough(object_name, passthrough);
}

/// Limit what the window draws, and where it takes clicks, to `rects` (JSON
/// `[[x, y, w, h], …]`, logical px); `[]`: the whole window again.
pub fn set_window_shape(object_name: &QString, rects: &QString) {
    ffi::set_window_mask(object_name, &mask_rects(&rects.to_string()));
}

/// Windows always composites translucent windows.
pub fn see_through() -> bool {
    true
}

/// `[[x, y, w, h], …]` → flat `[x, y, w, h, …]` covering every pixel they touch; empty
/// ones dropped.
fn mask_rects(json: &str) -> Vec<i32> {
    let rects: Vec<[f64; 4]> = serde_json::from_str(json).unwrap_or_default();
    rects
        .iter()
        .filter(|r| r[2] > 0.0 && r[3] > 0.0)
        .flat_map(|&[x, y, w, h]| {
            let (x0, y0) = (x.floor(), y.floor());
            let (x1, y1) = ((x + w).ceil(), (y + h).ceil());
            [x0, y0, x1 - x0, y1 - y0].map(|v| v as i32)
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn mask_rects_cover_fractional_pixels() {
        assert_eq!(
            mask_rects("[[10, 20, 30, 40], [1.5, 2.5, 2, 2], [3, 3, 0, 3]]"),
            [10, 20, 30, 40, 1, 2, 3, 3]
        );
        assert!(mask_rects("[]").is_empty());
        assert!(mask_rects("nonsense").is_empty());
    }
}
