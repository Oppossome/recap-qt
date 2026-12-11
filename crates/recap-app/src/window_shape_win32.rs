//! Where Recap's overlay windows take clicks and what they draw, on Windows.

use cxx_qt_lib::QString;

use crate::bridge::native::ffi;

/// Only this rectangle of the window takes pointer input (logical px); an empty one means
/// the whole window again.
pub fn set_input_region(object_name: &QString, x: i32, y: i32, w: i32, h: i32) {
    ffi::set_input_region(object_name, x, y, w, h);
}

/// Let pointer input and drops through the window (drag-out from History) or not.
pub fn set_input_passthrough(object_name: &QString, passthrough: bool) {
    ffi::set_input_passthrough(object_name, passthrough);
}

/// Limit what the window draws to `rects` (JSON `[[x, y, w, h], …]`, logical px). Not there
/// yet: cutting the recording overlay down comes with milestone 5 (docs/03-windows §05).
pub fn set_window_shape(_object_name: &QString, _rects: &QString) {}

/// Windows always composites translucent windows.
pub fn see_through() -> bool {
    true
}
