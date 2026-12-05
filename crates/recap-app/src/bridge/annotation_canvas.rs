//! `AnnotationCanvas`: a QML item that draws the annotations of one screen's region.
//!
//! `paint` may run on Qt's render thread, where the GUI-thread controller is out of reach.
//! So the scene is recorded into a [`DisplayList`] on the GUI thread whenever `revision`
//! changes, and `paint` only replays it through [`QtPainter`].

use std::pin::Pin;

use cxx_qt::CxxQtType;
use cxx_qt_lib::QPainter;
use recap_annotate::DisplayList;

use crate::controller;
use crate::qt_painter::QtPainter;

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!(<QtQuick/QQuickPaintedItem>);
        type QQuickPaintedItem;

        include!("cxx-qt-lib/qpainter.h");
        type QPainter = cxx_qt_lib::QPainter;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[base = QQuickPaintedItem]
        /// Index into the frozen desktop, matching `Qt.application.screens`.
        #[qproperty(i32, screen_index, READ, WRITE = set_screen_index, NOTIFY)]
        /// Bind to `Overlay.annotationRev`.
        #[qproperty(i32, revision, READ, WRITE = set_revision, NOTIFY)]
        type AnnotationCanvas = super::AnnotationCanvasRust;

        fn set_screen_index(self: Pin<&mut AnnotationCanvas>, value: i32);
        fn set_revision(self: Pin<&mut AnnotationCanvas>, value: i32);

        #[cxx_override]
        unsafe fn paint(self: Pin<&mut AnnotationCanvas>, painter: *mut QPainter);
    }

    unsafe extern "RustQt" {
        #[inherit]
        fn update(self: Pin<&mut AnnotationCanvas>);
    }

    impl cxx_qt::Constructor<(), NewArguments = (), BaseArguments = (), InitializeArguments = ()>
        for AnnotationCanvas
    {
    }
}

#[derive(Default)]
pub struct AnnotationCanvasRust {
    screen_index: i32,
    revision: i32,
    scene: DisplayList,
    /// Device pixels per logical pixel of the screen.
    scale: f64,
}

impl cxx_qt::Constructor<()> for qobject::AnnotationCanvas {
    type NewArguments = ();
    type BaseArguments = ();
    type InitializeArguments = ();

    fn route_arguments(_: ()) -> ((), (), ()) {
        ((), (), ())
    }

    fn new(_: ()) -> AnnotationCanvasRust {
        AnnotationCanvasRust {
            scale: 1.0,
            ..Default::default()
        }
    }
}

impl qobject::AnnotationCanvas {
    fn set_screen_index(mut self: Pin<&mut Self>, value: i32) {
        if self.screen_index != value {
            self.as_mut().rust_mut().screen_index = value;
            self.as_mut().screen_index_changed();
            self.record();
        }
    }

    fn set_revision(mut self: Pin<&mut Self>, value: i32) {
        if self.revision != value {
            self.as_mut().rust_mut().revision = value;
            self.as_mut().revision_changed();
            self.record();
        }
    }

    fn record(mut self: Pin<&mut Self>) {
        let (scene, scale) = match usize::try_from(self.screen_index) {
            Ok(i) => controller::with(|c| (c.annotation_scene(i), c.scale(i))),
            Err(_) => (DisplayList::new(), 1.0),
        };
        let was_empty = self.scene.is_empty();
        if was_empty && scene.is_empty() {
            return;
        }
        let mut rust = self.as_mut().rust_mut();
        rust.scene = scene;
        rust.scale = if scale > 0.0 { scale } else { 1.0 };
        self.update();
    }

    unsafe fn paint(self: Pin<&mut Self>, painter: *mut QPainter) {
        if self.scene.is_empty() {
            return;
        }
        // SAFETY: Qt passes a valid painter for the duration of the call.
        let Some(painter) = (unsafe { painter.as_mut() }) else {
            return;
        };
        let mut p = QtPainter::new(unsafe { Pin::new_unchecked(painter) });
        // The scene is in device pixels; the item in logical ones.
        p.scale(1.0 / self.scale);
        self.scene.replay(&mut p);
    }
}
