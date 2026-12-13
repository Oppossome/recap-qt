//! `ScrollPreview`: the scrolling capture's live preview (FEATURES › 09 › Live preview), the
//! image the stitcher drew last (gaps, dimmed parts and the purple frame are in it).

use std::pin::Pin;

use cxx_qt::CxxQtType;
use cxx_qt_lib::{QImage, QPainter, QPainterRenderHint, QRect};

use crate::bridge::frozen_screen::wrap_shared;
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
        /// Bind to `Overlay.scrollPreviewRev` so each new preview is drawn.
        #[qproperty(i32, revision, READ, WRITE = set_revision, NOTIFY)]
        type ScrollPreview = super::ScrollPreviewRust;

        fn set_revision(self: Pin<&mut ScrollPreview>, value: i32);

        #[cxx_override]
        unsafe fn paint(self: Pin<&mut ScrollPreview>, painter: *mut QPainter);
    }

    unsafe extern "RustQt" {
        #[inherit]
        fn update(self: Pin<&mut ScrollPreview>);
        #[inherit]
        fn size(self: &ScrollPreview) -> QSizeF;
    }

    impl cxx_qt::Constructor<(), NewArguments = (), BaseArguments = (), InitializeArguments = ()>
        for ScrollPreview
    {
    }
}

#[derive(Default)]
pub struct ScrollPreviewRust {
    revision: i32,
    image: Option<QImage>,
}

impl cxx_qt::Constructor<()> for qobject::ScrollPreview {
    type NewArguments = ();
    type BaseArguments = ();
    type InitializeArguments = ();

    fn route_arguments(_: ()) -> ((), (), ()) {
        ((), (), ())
    }

    fn new(_: ()) -> ScrollPreviewRust {
        ScrollPreviewRust::default()
    }
}

impl qobject::ScrollPreview {
    fn set_revision(mut self: Pin<&mut Self>, value: i32) {
        if self.revision == value {
            return;
        }
        self.as_mut().rust_mut().revision = value;
        self.as_mut().revision_changed();
        let frame = controller::with(|c| c.scroll().and_then(|s| s.preview.clone()));
        self.as_mut().rust_mut().image = frame.map(wrap_shared);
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
            size.width().round() as i32,
            size.height().round() as i32,
        );
        painter
            .as_mut()
            .set_render_hint(QPainterRenderHint::SmoothPixmapTransform, true);
        painter.as_mut().draw_image(&target, image);
    }
}
