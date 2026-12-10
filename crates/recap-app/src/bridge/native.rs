//! Qt calls that cxx-qt-lib does not wrap (cpp/native.cpp). GUI thread only.
//!
//! Not a QObject bridge, but it lives here because cxx-qt-build needs every bridge file in
//! one directory.

#[cxx_qt::bridge]
pub mod ffi {
    unsafe extern "C++" {
        include!("recap/native.h");
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
        include!("cxx-qt-lib/qrect.h");
        type QRect = cxx_qt_lib::QRect;

        #[namespace = "recap"]
        fn init_application();
        #[namespace = "recap"]
        fn quit_application(code: i32);

        #[namespace = "recap"]
        fn screen_count() -> i32;
        #[namespace = "recap"]
        fn primary_screen() -> i32;
        #[namespace = "recap"]
        fn screen_name(index: i32) -> QString;
        #[namespace = "recap"]
        fn screen_geometry(index: i32) -> QRect;
        #[namespace = "recap"]
        fn screen_scale(index: i32) -> f64;

        #[namespace = "recap"]
        fn set_clipboard_image(rgba: &[u8], width: i32, height: i32) -> bool;
        #[namespace = "recap"]
        fn set_clipboard_text(text: &QString);
        #[namespace = "recap"]
        fn set_clipboard_url(url: &QString);
        #[namespace = "recap"]
        fn set_input_region(object_name: &QString, x: i32, y: i32, w: i32, h: i32);
        #[namespace = "recap"]
        fn platform_is_x11() -> bool;
        #[namespace = "recap"]
        fn x11_window(object_name: &QString, device_pixel_ratio: &mut f64) -> u32;
        #[namespace = "recap"]
        fn set_layer_keyboard_mode(object_name: &QString, mode: i32);
        #[namespace = "recap"]
        fn quit_when_idle();
        #[namespace = "recap"]
        fn set_cards_shown(shown: bool);
        #[namespace = "recap"]
        fn hold_clipboard();
        #[namespace = "recap"]
        fn setup_layer_window(object_name: &QString, right: bool, margin: i32) -> bool;
        #[namespace = "recap"]
        fn setup_layer_fullscreen(
            object_name: &QString,
            keyboard: bool,
            active_screen: bool,
        ) -> bool;
        #[namespace = "recap"]
        fn set_layer_keyboard(object_name: &QString, keyboard: bool);
        #[namespace = "recap"]
        fn set_input_passthrough(object_name: &QString, passthrough: bool);
        #[namespace = "recap"]
        fn set_history_shown(shown: bool);
        #[namespace = "recap"]
        fn job_started();
        #[namespace = "recap"]
        fn job_finished();

        include!("cxx-qt-lib/qpainter.h");
        type QPainter = cxx_qt_lib::QPainter;

        #[namespace = "recap"]
        #[allow(clippy::too_many_arguments)]
        fn paint_stroke(
            painter: Pin<&mut QPainter>,
            path: &[f64],
            argb: u32,
            width: f64,
            round_cap: bool,
            dash_on: f64,
            dash_off: f64,
        );
        #[namespace = "recap"]
        fn paint_fill(painter: Pin<&mut QPainter>, path: &[f64], argb: u32);
        #[namespace = "recap"]
        #[allow(clippy::too_many_arguments)]
        fn paint_text(
            painter: Pin<&mut QPainter>,
            x: f64,
            y: f64,
            w: f64,
            h: f64,
            centre: bool,
            px: f64,
            weight: i32,
            text: &str,
            argb: u32,
        );
        #[namespace = "recap"]
        #[allow(clippy::too_many_arguments)]
        fn paint_image(
            painter: Pin<&mut QPainter>,
            x: f64,
            y: f64,
            w: f64,
            h: f64,
            rgba: &[u8],
            width: i32,
            height: i32,
        );
        #[namespace = "recap"]
        fn paint_clip(painter: Pin<&mut QPainter>, x: f64, y: f64, w: f64, h: f64);
        #[namespace = "recap"]
        fn paint_scale(painter: Pin<&mut QPainter>, s: f64);
        #[namespace = "recap"]
        fn paint_translate(painter: Pin<&mut QPainter>, dx: f64, dy: f64);
        #[namespace = "recap"]
        fn text_width(text: &str, px: f64, weight: i32) -> f64;
        #[namespace = "recap"]
        #[allow(clippy::too_many_arguments)]
        fn paint_image_cover(
            painter: Pin<&mut QPainter>,
            w: f64,
            h: f64,
            radius: f64,
            rgba: &[u8],
            width: i32,
            height: i32,
        );

        #[namespace = "recap"]
        type ImageCanvas;
        #[namespace = "recap"]
        fn image_canvas_new(rgba: &mut [u8], width: i32, height: i32) -> UniquePtr<ImageCanvas>;
        #[namespace = "recap"]
        fn image_canvas_painter(canvas: Pin<&mut ImageCanvas>) -> Pin<&mut QPainter>;

        include!("cxx-qt-lib/qbytearray.h");
        type QByteArray = cxx_qt_lib::QByteArray;

        #[namespace = "recap"]
        #[allow(clippy::too_many_arguments)]
        fn paint_linear_gradient(
            painter: Pin<&mut QPainter>,
            x: f64,
            y: f64,
            w: f64,
            h: f64,
            x0: f64,
            y0: f64,
            x1: f64,
            y1: f64,
            argb0: u32,
            argb1: u32,
        );
        #[namespace = "recap"]
        fn paint_clip_path(painter: Pin<&mut QPainter>, path: &[f64]);
        #[namespace = "recap"]
        #[allow(clippy::too_many_arguments)]
        fn paint_image_smooth(
            painter: Pin<&mut QPainter>,
            x: f64,
            y: f64,
            w: f64,
            h: f64,
            rgba: &[u8],
            width: i32,
            height: i32,
        );
        #[namespace = "recap"]
        fn encode_image(
            rgba: &[u8],
            width: i32,
            height: i32,
            format: &str,
            quality: i32,
        ) -> QByteArray;
        #[namespace = "recap"]
        fn load_image_rgba(path: &str, width: &mut i32, height: &mut i32) -> QByteArray;
        #[namespace = "recap"]
        fn clipboard_image_rgba(width: &mut i32, height: &mut i32) -> QByteArray;
        #[namespace = "recap"]
        fn set_editors_open(count: i32);
        #[namespace = "recap"]
        fn set_resident(resident: bool);
        #[namespace = "recap"]
        fn setup_layer_pinned(object_name: &QString, x: i32, y: i32) -> bool;
        #[namespace = "recap"]
        fn move_layer_window(object_name: &QString, x: i32, y: i32);
        #[namespace = "recap"]
        fn setup_layer_pin_drag(object_name: &QString) -> bool;
    }
}

pub use ffi::{
    hold_clipboard, init_application, quit_application, quit_when_idle, set_cards_shown,
    set_clipboard_text, set_clipboard_url, set_history_shown, set_layer_keyboard,
    set_layer_keyboard_mode, setup_layer_fullscreen, setup_layer_window,
};

/// Background work the process must finish before it may quit. The work counts from
/// [`JobGuard::start`] until the guard is dropped, however that happens: finished, failed,
/// panicked, or a queued closure that holds it thrown away. Any thread.
#[must_use = "the job ends when the guard is dropped"]
pub struct JobGuard(());

impl JobGuard {
    pub fn start() -> Self {
        ffi::job_started();
        JobGuard(())
    }
}

impl Drop for JobGuard {
    fn drop(&mut self) {
        ffi::job_finished();
    }
}

use cxx_qt_lib::QString;
use recap_capture::ScreenLayout;
use recap_capture::x11::Shape;
use recap_core::{Frame, PxRect, Scale};

/// Qt's screens, in `Qt.application.screens` order.
pub fn screens() -> Vec<ScreenLayout> {
    (0..ffi::screen_count())
        .map(|i| {
            let g = ffi::screen_geometry(i);
            ScreenLayout {
                name: ffi::screen_name(i).to_string(),
                logical: PxRect::new(
                    g.x(),
                    g.y(),
                    g.width().max(0) as u32,
                    g.height().max(0) as u32,
                ),
                scale: Scale(ffi::screen_scale(i)),
            }
        })
        .collect()
}

pub fn primary_screen() -> usize {
    ffi::primary_screen().max(0) as usize
}

pub fn set_clipboard_image(frame: &Frame) -> bool {
    ffi::set_clipboard_image(frame.data(), frame.width() as i32, frame.height() as i32)
}

fn frame_from(bytes: &cxx_qt_lib::QByteArray, w: i32, h: i32) -> Option<Frame> {
    if w <= 0 || h <= 0 {
        return None;
    }
    Frame::new(
        recap_core::PxSize::new(w as u32, h as u32),
        bytes.as_slice().to_vec(),
    )
    .ok()
}

/// Any image format Qt reads (PNG, JPEG, WebP…).
pub fn load_image(path: &std::path::Path) -> Option<Frame> {
    let (mut w, mut h) = (0, 0);
    let bytes = ffi::load_image_rgba(&path.to_string_lossy(), &mut w, &mut h);
    frame_from(&bytes, w, h)
}

/// The image on the clipboard, if any.
pub fn clipboard_image() -> Option<Frame> {
    let (mut w, mut h) = (0, 0);
    let bytes = ffi::clipboard_image_rgba(&mut w, &mut h);
    frame_from(&bytes, w, h)
}

/// Encode as `"PNG"` or `"JPG"` (`quality` 0–100, used by JPEG).
pub fn encode(frame: &Frame, format: &str, quality: i32) -> Option<Vec<u8>> {
    let bytes = ffi::encode_image(
        frame.data(),
        frame.width() as i32,
        frame.height() as i32,
        format,
        quality,
    );
    (!bytes.is_empty()).then(|| bytes.as_slice().to_vec())
}

pub use ffi::{
    move_layer_window, set_editors_open, set_resident, setup_layer_pin_drag, setup_layer_pinned,
};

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
