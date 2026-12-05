//! `CaptureThumb`: a QML item that draws a Quick access card's thumbnail, scaled to cover
//! the item with rounded corners (`.cap .thumb` in shared.css).
//!
//! The thumbnail is loaded on the GUI thread when `card_id` or `source` changes; `paint` (possibly on
//! the render thread) only draws the frame it holds.

use std::pin::Pin;
use std::sync::Arc;

use cxx_qt::CxxQtType;
use cxx_qt_lib::{QPainter, QString, QUrl};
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
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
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
        /// Or a PNG file (`file://` URL), e.g. a History thumbnail.
        #[qproperty(QString, source, READ, WRITE = set_source, NOTIFY)]
        #[qproperty(f64, radius)]
        /// The card has a thumbnail (videos get theirs with recording).
        #[qproperty(bool, has_image, READ, NOTIFY)]
        type CaptureThumb = super::CaptureThumbRust;

        fn set_card_id(self: Pin<&mut CaptureThumb>, value: i32);
        fn set_source(self: Pin<&mut CaptureThumb>, value: QString);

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
    source: QString,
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
            source: QString::default(),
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
        self.reload();
    }

    fn set_source(mut self: Pin<&mut Self>, value: QString) {
        if self.source == value {
            return;
        }
        self.as_mut().rust_mut().source = value;
        self.as_mut().source_changed();
        self.reload();
    }

    /// The Quick access card's thumbnail, else the PNG at `source`.
    fn reload(mut self: Pin<&mut Self>) {
        let from_card = u64::try_from(self.card_id)
            .ok()
            .and_then(|id| controller::with(|c| c.quick().get(id)?.thumb.clone()));
        let frame = from_card.or_else(|| {
            if self.source.is_empty() {
                return None;
            }
            if let Some(id) = self.source.to_string().strip_prefix("pin:") {
                return crate::pins::get(id.parse().ok()?).map(|p| p.frame);
            }
            let path = QUrl::from(&self.source)
                .to_local_file_or_default()
                .to_string();
            let png = std::fs::read(&path).ok()?;
            Frame::from_png(&png).ok().map(Arc::new)
        });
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
