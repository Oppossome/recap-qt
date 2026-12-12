//! Rectangles from QML for window shapes and input regions (`window_shape`).

use recap_core::PxRect;

/// `[x, y, w, h]` in logical px → the window's device px, covering every pixel it touches.
pub fn to_device([x, y, w, h]: [f64; 4], dpr: f64) -> PxRect {
    let (x0, y0) = ((x * dpr).floor(), (y * dpr).floor());
    let (x1, y1) = (((x + w) * dpr).ceil(), ((y + h) * dpr).ceil());
    PxRect::new(x0 as i32, y0 as i32, (x1 - x0) as u32, (y1 - y0) as u32)
}

/// `[[x, y, w, h], …]` in logical px → device rects covering them; empty ones dropped.
pub fn shape_rects(json: &str, dpr: f64) -> Vec<PxRect> {
    let rects: Vec<[f64; 4]> = serde_json::from_str(json).unwrap_or_default();
    rects
        .iter()
        .filter(|r| r[2] > 0.0 && r[3] > 0.0)
        .map(|&r| to_device(r, dpr))
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn shape_rects_from_qml_cover_fractional_pixels() {
        assert_eq!(
            shape_rects("[[10, 20, 30, 40], [3, 3, 3, 3]]", 1.5),
            [PxRect::new(15, 30, 45, 60), PxRect::new(4, 4, 5, 5)]
        );
        assert_eq!(
            shape_rects("[[1.5, 2, 10, 0], [0.5, 1, 2, 3]]", 2.0),
            [PxRect::new(1, 2, 4, 6)]
        );
        assert!(shape_rects("nonsense", 1.0).is_empty());
    }
}
