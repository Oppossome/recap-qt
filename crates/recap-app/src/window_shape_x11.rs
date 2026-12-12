//! Where Recap's overlay windows take clicks and what they draw, on Linux. On X11 Recap
//! shapes the window itself ([`recap_capture::x11::set_shape`]); on Wayland Qt does it.

use cxx_qt_lib::QString;
use recap_capture::x11::Shape;
use recap_core::PxRect;

use crate::bridge::native::ffi;

/// The X id of one of our windows on X11, with its device pixel ratio.
fn x11_window(object_name: &QString) -> Option<(u32, f64)> {
    let mut dpr = 1.0;
    let id = ffi::x11_window(object_name, &mut dpr);
    (id != 0).then_some((id, dpr))
}

/// `[x, y, w, h]` in logical px → the window's device px, covering every pixel it touches.
fn to_device([x, y, w, h]: [f64; 4], dpr: f64) -> PxRect {
    let (x0, y0) = ((x * dpr).floor(), (y * dpr).floor());
    let (x1, y1) = (((x + w) * dpr).ceil(), ((y + h) * dpr).ceil());
    PxRect::new(x0 as i32, y0 as i32, (x1 - x0) as u32, (y1 - y0) as u32)
}

/// Windows can take pointer input in one rectangle and draw everywhere.
pub const INPUT_REGIONS: bool = true;

/// Only this rectangle of the window takes pointer input (logical px); an empty one means
/// the whole window again. The recording overlay lets everything but its control bar through.
pub fn set_input_region(object_name: &QString, x: i32, y: i32, w: i32, h: i32) {
    match x11_window(object_name) {
        Some((id, dpr)) => {
            let rect = (w > 0 && h > 0).then(|| to_device([x, y, w, h].map(f64::from), dpr));
            recap_capture::x11::set_shape(
                id,
                Shape::Input,
                rect.as_ref().map(std::slice::from_ref),
            );
        }
        None => ffi::set_input_region(object_name, x, y, w, h),
    }
}

/// Let pointer input and drops through the window (drag-out from History) or not.
pub fn set_input_passthrough(object_name: &QString, passthrough: bool) {
    match x11_window(object_name) {
        Some((id, _)) => {
            recap_capture::x11::set_shape(id, Shape::Input, passthrough.then_some(&[]));
        }
        None => ffi::set_input_passthrough(object_name, passthrough),
    }
}

/// X11 only: limit what the window draws to `rects` (JSON `[[x, y, w, h], …]`, logical px);
/// `[]`: the whole window again. For overlays where nothing composites translucent windows.
pub fn set_window_shape(object_name: &QString, rects: &QString) {
    if let Some((id, dpr)) = x11_window(object_name) {
        let device = shape_rects(&rects.to_string(), dpr);
        let region = (!device.is_empty()).then_some(&device[..]);
        recap_capture::x11::set_shape(id, Shape::Bounding, region);
    }
}

/// Whether translucent overlay windows show what is under them. False only on X11 without
/// a compositing manager.
pub fn see_through() -> bool {
    !ffi::platform_is_x11() || recap_capture::x11::compositing()
}

/// `[[x, y, w, h], …]` in logical px → device rects covering them; empty ones dropped.
fn shape_rects(json: &str, dpr: f64) -> Vec<PxRect> {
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
