//! Where Recap's overlay windows take clicks and what they draw, on Windows. A window has
//! no input region of its own here: it takes clicks wherever it is not cut away
//! (docs/03-windows §05).

use cxx_qt_lib::QString;

use crate::bridge::native::ffi;
use crate::shape::shape_rects;

/// No input region on Windows: the recording overlay is cut down to what it draws
/// ([`set_window_shape`]), and takes clicks only there.
pub fn set_input_region(_object_name: &QString, _x: i32, _y: i32, _w: i32, _h: i32) {}

/// Let pointer input and drops through the window (drag-out from History) or not.
pub fn set_input_passthrough(object_name: &QString, passthrough: bool) {
    ffi::set_input_passthrough(object_name, passthrough);
}

/// Limit what the window draws, and where it takes clicks, to `rects` (JSON
/// `[[x, y, w, h], …]`, logical px); `[]`: the whole window again.
pub fn set_window_shape(object_name: &QString, rects: &QString) {
    let flat: Vec<i32> = shape_rects(&rects.to_string(), 1.0)
        .iter()
        .flat_map(|r| [r.x, r.y, r.width as i32, r.height as i32])
        .collect();
    ffi::set_window_mask(object_name, &flat);
}

/// Windows always composites translucent windows.
pub fn see_through() -> bool {
    true
}
