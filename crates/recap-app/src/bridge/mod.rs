//! cxx-qt bridges. Bridges are thin: they convert units, forward to the logic crates and
//! emit signals (architecture §04 › recap-app).

pub mod annotation_canvas;
pub mod annotation_host;
pub mod capture_thumb;
pub mod daemon;
pub mod editor_session;
pub mod frozen_screen;
pub mod gifs;
pub mod history;
pub mod loupe;
pub mod native;
pub mod overlay;
pub mod quick_access;
pub mod scroll_preview;
pub mod settings;
pub mod trimmer;
pub mod windows;

use std::pin::Pin;

use cxx_qt_lib::QString;
use recap_core::CaptureKind;
use recap_core::selection::CursorHint;

use crate::captures::Toast;

pub(crate) fn qs(s: &str) -> QString {
    QString::from(s)
}

/// The `Qt::CursorShape` value for a cursor hint.
pub(crate) fn qt_cursor(c: CursorHint) -> i32 {
    match c {
        CursorHint::Arrow => 0,
        CursorHint::Crosshair => 2,
        CursorHint::Text => 4,
        CursorHint::ResizeVertical => 5,
        CursorHint::ResizeHorizontal => 6,
        CursorHint::ResizeDiagonalUp => 7,
        CursorHint::ResizeDiagonalDown => 8,
        CursorHint::Move => 9,
        CursorHint::Grab => 17,
        CursorHint::Grabbing => 18,
    }
}

/// The id QML knows a capture's kind by.
pub(crate) fn kind_id(k: CaptureKind) -> &'static str {
    match k {
        CaptureKind::Screenshot => "shot",
        CaptureKind::Recording => "rec",
        CaptureKind::Gif => "gif",
    }
}

/// Set a property of `$this` and notify, if the value changed. True if it changed.
macro_rules! set {
    ($this:ident, $field:ident, $value:expr, $notify:ident) => {{
        let value = $value;
        let changed = $this.$field != value;
        if changed {
            $this.as_mut().rust_mut().$field = value;
            $this.as_mut().$notify();
        }
        changed
    }};
}
pub(crate) use set;

/// A bridge with a `toast(text, icon, tone)` signal: show a [`Toast`] with it.
pub(crate) trait Say {
    fn say(self: Pin<&mut Self>, t: Toast);
}

macro_rules! say {
    ($($bridge:ident::$t:ident),*) => {$(
        impl Say for $bridge::qobject::$t {
            fn say(self: Pin<&mut Self>, t: Toast) {
                self.toast(qs(&t.text), qs(t.icon), qs(t.tone));
            }
        }
    )*};
}
say!(
    editor_session::EditorSession,
    gifs::Gifs,
    history::History,
    overlay::Overlay,
    quick_access::QuickAccess,
    trimmer::TrimmerSession,
    windows::Windows
);
