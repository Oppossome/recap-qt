//! `CaptureThumb`: a QML item that draws a Quick access card's thumbnail, scaled to cover
//! the item with rounded corners (`.cap .thumb` in shared.css).
//!
//! The thumbnail is fetched on the GUI thread when `card_id` changes; `paint` (possibly on
//! the render thread) only draws the frame it holds.

use std::pin::Pin;
use std::sync::Arc;

use cxx_qt::CxxQtType;
use cxx_qt_lib::QPainter;
use recap_core::Frame;

use crate::bridge::native::ffi;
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
        /// The Quick access card to show.
        #[qproperty(i32, card_id, READ, WRITE = set_card_id, NOTIFY)]
        #[qproperty(f64, radius)]
        /// The card has a thumbnail (videos get theirs with recording).
        #[qproperty(bool, has_image, READ, NOTIFY)]
        type CaptureThumb = super::CaptureThumbRust;

        fn set_card_id(self: Pin<&mut CaptureThumb>, value: i32);

        #[cxx_override]
        unsafe fn paint(self: Pin<&mut CaptureThumb>, painter: *mut QPainter);
    }

    unsafe extern "RustQt" {
        #[inherit]
        fn update(self: Pin<&mut CaptureThumb>);
        #[inherit]
        fn size(self: &CaptureThumb) -> QSizeF;
    }

    impl cxx_qt::Constructor<(), NewArguments = (), BaseArguments = (), InitializeArguments = ()>
        for CaptureThumb
    {
    }
}

pub struct CaptureThumbRust {
    card_id: i32,
    radius: f64,
    has_image: bool,
    frame: Option<Arc<Frame>>,
}

impl cxx_qt::Constructor<()> for qobject::CaptureThumb {
    type NewArguments = ();
    type BaseArguments = ();
    type InitializeArguments = ();

    fn route_arguments(_: ()) -> ((), (), ()) {
        ((), (), ())
    }

    fn new(_: ()) -> CaptureThumbRust {
        CaptureThumbRust {
            card_id: -1,
            radius: 8.0,
            has_image: false,
            frame: None,
        }
    }
}

impl qobject::CaptureThumb {
    fn set_card_id(mut self: Pin<&mut Self>, value: i32) {
        if self.card_id == value {
            return;
        }
        self.as_mut().rust_mut().card_id = value;
        self.as_mut().card_id_changed();
        let frame = u64::try_from(value)
            .ok()
            .and_then(|id| controller::with(|c| c.quick().get(id)?.thumb.clone()));
        let has = frame.is_some();
        self.as_mut().rust_mut().frame = frame;
        if self.has_image != has {
            self.as_mut().rust_mut().has_image = has;
            self.as_mut().has_image_changed();
        }
        self.update();
    }

    unsafe fn paint(self: Pin<&mut Self>, painter: *mut QPainter) {
        let Some(frame) = &self.frame else { return };
        // SAFETY: Qt passes a valid painter for the duration of the call.
        let Some(painter) = (unsafe { painter.as_mut() }) else {
            return;
        };
        let size = self.size();
        ffi::paint_image_cover(
            unsafe { Pin::new_unchecked(painter) },
            size.width(),
            size.height(),
            self.radius,
            frame.data(),
            frame.width() as i32,
            frame.height() as i32,
        );
    }
}
