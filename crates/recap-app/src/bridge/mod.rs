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

use cxx_qt_lib::QString;
use recap_core::selection::CursorHint;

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

/// Set a property of `$this` and notify, if the value changed.
macro_rules! set {
    ($this:ident, $field:ident, $value:expr, $notify:ident) => {{
        let value = $value;
        if $this.$field != value {
            $this.as_mut().rust_mut().$field = value;
            $this.as_mut().$notify();
        }
    }};
}
pub(crate) use set;
