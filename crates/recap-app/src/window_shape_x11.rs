//! Where Recap's overlay windows take clicks and what they draw, on Linux. On X11 Recap
//! shapes the window itself ([`recap_capture::x11::set_shape`]); on Wayland Qt does it.

use cxx_qt_lib::QString;
use recap_capture::x11::Shape;

use crate::bridge::native::ffi;
use crate::shape::{shape_rects, to_device};

/// The X id of one of our windows on X11, with its device pixel ratio.
fn x11_window(object_name: &QString) -> Option<(u32, f64)> {
    let mut dpr = 1.0;
    let id = ffi::x11_window(object_name, &mut dpr);
    (id != 0).then_some((id, dpr))
}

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
        None => {
            let rect = [x, y, w, h];
            let rects: &[i32] = if w > 0 && h > 0 { &rect } else { &[] };
            ffi::set_window_mask(object_name, rects);
        }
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

/// X11 without a compositing manager only: limit what the window draws to `rects` (JSON
/// `[[x, y, w, h], …]`, logical px); `[]`: the whole window again. Elsewhere translucent
/// parts show what is under them, and the input region decides where clicks go.
pub fn set_window_shape(object_name: &QString, rects: &QString) {
    if let Some((id, dpr)) = x11_window(object_name)
        && !recap_capture::x11::compositing()
    {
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
