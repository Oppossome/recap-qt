//! `Windows` QML singleton: the [`WindowRegistry`] (architecture §05 › Window sessions).
//!
//! Requests in ([`OpenRequest`]) are the only way anything opens an Editor; QML creates the
//! window, and its `EditorSession` takes the request's input by id. Sessions report back
//! through [`capture_finished`] (an export to hand to Quick access and History).
//!
//! [`WindowRegistry`]: self

use std::collections::BTreeMap;
use std::path::PathBuf;
use std::pin::Pin;
use std::sync::{Arc, Mutex};

use cxx_qt::{CxxQtThread, CxxQtType, Threading};
use cxx_qt_lib::QString;
use recap_core::Frame;

use crate::bridge::native;

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[qml_singleton]
        /// Editor windows open.
        #[qproperty(i32, editors, READ, NOTIFY)]
        type Windows = super::WindowsRust;

        /// Open an image file in a new Editor (`recap edit <file>`). False if unreadable.
        #[qinvokable]
        fn open_file(self: Pin<&mut Windows>, path: QString) -> bool;
        /// An Editor window appeared / closed (keeps the process alive meanwhile).
        #[qinvokable]
        fn editor_opened(self: Pin<&mut Windows>);
        #[qinvokable]
        fn editor_closed(self: Pin<&mut Windows>);

        /// QML: create an Editor window for request `request`.
        #[qsignal]
        fn open_editor(self: Pin<&mut Windows>, request: i32);
        /// A session finished a capture (export): Quick access and History have it now.
        #[qsignal]
        fn captures_changed(self: Pin<&mut Windows>);
        /// Show a toast where possible (e.g. a file could not be opened).
        #[qsignal]
        fn toast(self: Pin<&mut Windows>, text: QString, icon: QString, tone: QString);
    }

    impl cxx_qt::Threading for Windows {}
    impl cxx_qt::Initialize for Windows {}
}

/// What an Editor opens with.
#[derive(Debug, Clone)]
pub struct EditorInput {
    pub frame: Arc<Frame>,
    /// File name shown in the top bar, e.g. `Screenshot 2026-12-04 14-32-07.png`.
    pub name: String,
}

/// Requests in: the only way anything opens a window.
#[derive(Debug, Clone)]
pub enum OpenRequest {
    Editor(EditorInput),
}

#[derive(Default)]
pub struct WindowsRust {
    editors: i32,
}

struct Registry {
    next: i32,
    pending: BTreeMap<i32, OpenRequest>,
    thread: Option<CxxQtThread<qobject::Windows>>,
}

static REGISTRY: Mutex<Registry> = Mutex::new(Registry {
    next: 1,
    pending: BTreeMap::new(),
    thread: None,
});

fn registry() -> std::sync::MutexGuard<'static, Registry> {
    REGISTRY.lock().unwrap_or_else(|e| e.into_inner())
}

/// Ask for a window. Any thread. The process stays up until the window has taken it.
pub fn open(request: OpenRequest) {
    let (id, thread) = {
        let mut r = registry();
        let id = r.next;
        r.next += 1;
        r.pending.insert(id, request);
        (id, r.thread.clone())
    };
    native::job_started();
    let Some(thread) = thread else {
        // QML has not created the registry yet; it picks pending requests up when it does.
        return;
    };
    let _ = thread.queue(move |w| w.open_editor(id));
}

/// Open an Editor with `input`.
pub fn open_editor(input: EditorInput) {
    open(OpenRequest::Editor(input));
}

/// A session takes its request.
pub fn take(id: i32) -> Option<OpenRequest> {
    let taken = registry().pending.remove(&id);
    if taken.is_some() {
        native::job_finished();
    }
    taken
}

/// A session finished a capture (Quick access and History were updated): tell QML.
pub fn capture_finished() {
    if let Some(thread) = registry().thread.clone() {
        let _ = thread.queue(|w| w.captures_changed());
    }
}

impl cxx_qt::Initialize for qobject::Windows {
    fn initialize(self: Pin<&mut Self>) {
        let pending: Vec<i32> = {
            let mut r = registry();
            r.thread = Some(self.qt_thread());
            let ids: Vec<i32> = r.pending.keys().copied().collect();
            ids
        };
        let thread = self.qt_thread();
        for id in pending {
            let _ = thread.queue(move |w| w.open_editor(id));
        }
    }
}

impl qobject::Windows {
    fn open_file(mut self: Pin<&mut Self>, path: QString) -> bool {
        let path = PathBuf::from(path.to_string());
        let Some(frame) = native::load_image(&path) else {
            eprintln!("recap: could not open {} as an image", path.display());
            self.as_mut().toast(
                QString::from(&format!(
                    "Could not open {}",
                    path.file_name()
                        .map(|n| n.to_string_lossy())
                        .unwrap_or_default()
                )),
                QString::from("warn"),
                QString::from("error"),
            );
            return false;
        };
        let name = path
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_else(|| "Image.png".into());
        open_editor(EditorInput {
            frame: Arc::new(frame),
            name,
        });
        true
    }

    fn editor_opened(mut self: Pin<&mut Self>) {
        let n = self.editors + 1;
        self.as_mut().rust_mut().editors = n;
        self.as_mut().editors_changed();
        native::set_editors_open(n);
    }

    fn editor_closed(mut self: Pin<&mut Self>) {
        let n = (self.editors - 1).max(0);
        self.as_mut().rust_mut().editors = n;
        self.as_mut().editors_changed();
        native::set_editors_open(n);
        if n == 0 {
            // No daemon yet: the last window closing may end the process.
            native::quit_when_idle();
        }
    }
}

/// Run `f` on the GUI thread (where the controller lives). Any thread.
pub fn on_gui_thread(f: impl FnOnce() + Send + 'static) {
    if let Some(thread) = registry().thread.clone() {
        let _ = thread.queue(move |_| f());
    }
}
