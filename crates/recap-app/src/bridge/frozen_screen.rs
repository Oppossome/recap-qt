//! `FrozenScreen`: a QML item that draws one screen of the frozen desktop.
//!
//! The QImage wraps the frame's pixels without copying; the frame is kept alive until Qt
//! releases the image.

use cxx_qt_lib::c_void;
use std::pin::Pin;
use std::sync::Arc;

use cxx_qt::CxxQtType;
use cxx_qt_lib::{QImage, QImageFormat, QPainter, QPainterRenderHint, QRect};
use recap_core::Frame;

use crate::controller;

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!(<QtQuick/QQuickPaintedItem>);
        type QQuickPaintedItem;

        include!("cxx-qt-lib/qpainter.h");
        type QPainter = cxx_qt_lib::QPainter;
        include!("cxx-qt-lib/qsizef.h");
        type QSizeF = cxx_qt_lib::QSizeF;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[base = QQuickPaintedItem]
        /// Index into the frozen desktop, matching `Qt.application.screens`.
        #[qproperty(i32, screen_index, READ, WRITE = set_screen_index, NOTIFY)]
        /// Bind to `Overlay.generation` so new frames are picked up.
        #[qproperty(i32, generation, READ, WRITE = set_generation, NOTIFY)]
        type FrozenScreen = super::FrozenScreenRust;

        fn set_screen_index(self: Pin<&mut FrozenScreen>, value: i32);
        fn set_generation(self: Pin<&mut FrozenScreen>, value: i32);

        #[cxx_override]
        unsafe fn paint(self: Pin<&mut FrozenScreen>, painter: *mut QPainter);
    }

    unsafe extern "RustQt" {
        #[inherit]
        fn update(self: Pin<&mut FrozenScreen>);
        #[inherit]
        fn size(self: &FrozenScreen) -> QSizeF;
    }

    // QQuickPaintedItem takes a QQuickItem parent, not the QObject one cxx-qt passes by
    // default. QML parents the item itself.
    impl cxx_qt::Constructor<(), NewArguments = (), BaseArguments = (), InitializeArguments = ()>
        for FrozenScreen
    {
    }
}

#[derive(Default)]
pub struct FrozenScreenRust {
    screen_index: i32,
    generation: i32,
    image: Option<QImage>,
}

extern "C" fn release_frame(info: *mut c_void) {
    // SAFETY: `info` is the `Box<Arc<Frame>>` leaked in `wrap`, released exactly once by Qt.
    drop(unsafe { Box::from_raw(info.cast::<Arc<Frame>>()) });
}

/// A QImage over the frame's pixels.
fn wrap(frame: Frame) -> QImage {
    wrap_shared(Arc::new(frame))
}

/// A QImage over the pixels of a shared frame, which it keeps alive.
pub(crate) fn wrap_shared(frame: Arc<Frame>) -> QImage {
    let data = frame.data().as_ptr();
    let (w, h) = (frame.width() as i32, frame.height() as i32);
    let info = Box::into_raw(Box::new(frame)).cast::<c_void>();
    // SAFETY: RGBA8 rows are packed and 4-byte aligned, as QImage requires without an
    // explicit stride. The pixels are immutable and owned by `info` until `release_frame`.
    unsafe {
        QImage::from_raw_parts(
            data,
            w,
            h,
            QImageFormat::Format_RGBA8888,
            release_frame,
            info,
        )
    }
}

impl cxx_qt::Constructor<()> for qobject::FrozenScreen {
    type NewArguments = ();
    type BaseArguments = ();
    type InitializeArguments = ();

    fn route_arguments(_: ()) -> ((), (), ()) {
        ((), (), ())
    }

    fn new(_: ()) -> FrozenScreenRust {
        FrozenScreenRust::default()
    }
}

impl qobject::FrozenScreen {
    fn set_screen_index(mut self: Pin<&mut Self>, value: i32) {
        if self.screen_index != value {
            self.as_mut().rust_mut().screen_index = value;
            self.as_mut().screen_index_changed();
            self.reload();
        }
    }

    fn set_generation(mut self: Pin<&mut Self>, value: i32) {
        if self.generation != value {
            self.as_mut().rust_mut().generation = value;
            self.as_mut().generation_changed();
            self.reload();
        }
    }

    fn reload(mut self: Pin<&mut Self>) {
        let index = usize::try_from(self.screen_index).ok();
        let frame = controller::with(|c| {
            let d = c.desktop()?;
            Some(d.screens.get(index?)?.frame.clone())
        });
        self.as_mut().rust_mut().image = frame.map(wrap);
        self.update();
    }

    unsafe fn paint(self: Pin<&mut Self>, painter: *mut QPainter) {
        let Some(image) = &self.image else { return };
        // SAFETY: Qt passes a valid painter for the duration of the call.
        let Some(painter) = (unsafe { painter.as_mut() }) else {
            return;
        };
        let mut painter = unsafe { Pin::new_unchecked(painter) };
        let size = self.size();
        let target = QRect::new(
            0,
            0,
            size.width().ceil() as i32,
            size.height().ceil() as i32,
        );
        // Fractional scales draw the device-pixel frame slightly resized.
        painter
            .as_mut()
            .set_render_hint(QPainterRenderHint::SmoothPixmapTransform, true);
        painter.as_mut().draw_image(&target, image);
    }
}
