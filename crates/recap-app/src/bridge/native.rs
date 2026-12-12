//! Qt calls that cxx-qt-lib does not wrap (cpp/native.cpp; window placement in
//! cpp/native_linux.cpp or cpp/native_win32.cpp). GUI thread only.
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
        #[allow(dead_code)] // Not called on Windows.
        fn set_input_region(object_name: &QString, x: i32, y: i32, w: i32, h: i32);
        #[namespace = "recap"]
        #[allow(dead_code)] // Not called on Windows.
        fn platform_is_x11() -> bool;
        #[namespace = "recap"]
        #[allow(dead_code)] // Not called on Windows.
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
        #[allow(dead_code)] // Only called on Windows.
        fn set_window_mask(object_name: &QString, rects: &[i32]);
        #[namespace = "recap"]
        #[cfg(windows)]
        #[allow(dead_code)] // Only called in release builds.
        fn log_qt_to_stderr();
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

use recap_capture::ScreenLayout;
use recap_core::{Frame, PxRect, Scale};

pub use crate::window_shape::{
    see_through, set_input_passthrough, set_input_region, set_window_shape,
};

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

// The log of Windows release builds (`log_to_file` in lib.rs).
#[cfg(all(windows, not(debug_assertions)))]
pub use ffi::log_qt_to_stderr;
