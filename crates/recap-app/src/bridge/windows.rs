//! `Windows` QML singleton: the [`WindowRegistry`] (architecture §05 › Window sessions).
//!
//! Requests in ([`OpenRequest`]) are the only way anything opens an Editor; QML creates the
//! window, and its `EditorSession` takes the request's input by id. Sessions report back
//! through [`capture_finished`] (an export to hand to Quick access and History).
//!
//! [`WindowRegistry`]: self

use crate::bridge::Say;
use crate::captures::{self, Toast};
use recap_core::settings::SettingsSection;
use recap_core::sync::MutexExt;
use std::collections::BTreeMap;
use std::path::PathBuf;
use std::pin::Pin;
use std::sync::{Arc, Mutex};

use cxx_qt::{CxxQtThread, CxxQtType, Threading};
use cxx_qt_lib::QString;
use recap_core::Frame;

use crate::bridge::native::{self, JobGuard};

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
        type Windows = super::WindowsRust;

        /// Open an image file in a new Editor (`recap edit <file>`). False if unreadable.
        #[qinvokable]
        fn open_file(self: Pin<&mut Windows>, path: QString) -> bool;
        /// An Editor or Trimmer window appeared / closed (keeps the process alive
        /// meanwhile).
        #[qinvokable]
        fn window_opened(self: Pin<&mut Windows>);
        #[qinvokable]
        fn window_closed(self: Pin<&mut Windows>);
        /// Open a video in a new Trimmer (`recap trim <file>`). False if it does not exist.
        #[qinvokable]
        fn open_video(self: Pin<&mut Windows>, path: QString) -> bool;
        /// Open Settings (one window), at `section` (`recording`, `quick-access`…) or where it was.
        #[qinvokable]
        fn open_settings(self: Pin<&mut Windows>, section: QString);
        #[qinvokable]
        fn settings_opened(self: Pin<&mut Windows>);
        #[qinvokable]
        fn settings_closed(self: Pin<&mut Windows>);
        /// Where pinned image `id` opens: JSON `{screen, x, y, width, height}` (logical px).
        #[qinvokable]
        fn pin_info(self: &Windows, id: i32) -> QString;
        /// Pinned image `id` was closed.
        #[qinvokable]
        fn pin_closed(self: Pin<&mut Windows>, id: i32);
        /// Make the window `object_name` a pinned layer surface at (`x`, `y`) on its screen.
        #[qinvokable]
        fn place_pin(self: &Windows, object_name: &QString, x: i32, y: i32) -> bool;
        /// Move a pinned window (dropping it after a drag).
        #[qinvokable]
        fn move_pin(self: &Windows, object_name: &QString, x: i32, y: i32);
        /// Make the window `object_name` the layer a pin is drawn in while dragged. False
        /// without layer shell.
        #[qinvokable]
        fn place_pin_drag(self: &Windows, object_name: &QString) -> bool;

        /// Only this rectangle of window `object_name` takes the pointer (empty: all of it).
        #[qinvokable]
        fn set_input_region(self: &Windows, object_name: &QString, x: f64, y: f64, w: f64, h: f64);
        /// Let the pointer through window `object_name` (e.g. while a card is dragged out,
        /// so drops land on the windows underneath).
        #[qinvokable]
        fn set_passthrough(self: &Windows, object_name: &QString, on: bool);
        /// X11 without a compositing manager: draw only `rects` of window `object_name`
        /// (JSON `[[x, y, w, h], …]`, logical px); `[]`: all of it.
        #[qinvokable]
        fn set_shape(self: &Windows, object_name: &QString, rects: &QString);
        /// Give layer window `object_name` the keyboard (exclusive), or take it away.
        #[qinvokable]
        fn set_keyboard(self: &Windows, object_name: &QString, keyboard: bool);
        /// Keyboard for layer window `object_name`: 0 none, 1 exclusive, 2 after a click.
        #[qinvokable]
        fn set_keyboard_mode(self: &Windows, object_name: &QString, mode: i32);

        /// QML: create an Editor window for request `request`.
        #[qsignal]
        fn open_editor(self: Pin<&mut Windows>, request: i32);
        /// QML: create a Trimmer window for request `request`.
        #[qsignal]
        fn open_trimmer(self: Pin<&mut Windows>, request: i32);
        /// QML: show the Settings window (create it or raise it) at `section`.
        #[qsignal]
        fn show_settings(self: Pin<&mut Windows>, section: QString);
        /// QML: create a pinned image window for pin `id`.
        #[qsignal]
        fn open_pinned(self: Pin<&mut Windows>, id: i32);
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
    Trimmer(TrimmerInput),
}

/// What a Trimmer opens: a video file.
#[derive(Debug, Clone)]
pub struct TrimmerInput {
    pub path: PathBuf,
}

#[derive(Default)]
pub struct WindowsRust {
    /// Editor and Trimmer windows open (pins live in [`crate::pins`]).
    open: i32,
    /// The Settings window (there is only one) is open.
    settings: bool,
}

struct Registry {
    next: i32,
    /// Requests no window has taken yet; each keeps the process up until one does.
    pending: BTreeMap<i32, (OpenRequest, JobGuard)>,
    thread: Option<CxxQtThread<qobject::Windows>>,
    /// Work for the GUI thread posted before `thread` was known ([`post`]).
    deferred: Vec<GuiTask>,
}

type GuiTask = Box<dyn FnOnce(Pin<&mut qobject::Windows>) + Send>;

static REGISTRY: Mutex<Registry> = Mutex::new(Registry {
    next: 1,
    pending: BTreeMap::new(),
    thread: None,
    deferred: Vec::new(),
});

fn registry() -> std::sync::MutexGuard<'static, Registry> {
    REGISTRY.locked()
}

/// Run `f` with the registry object on the GUI thread. Any thread. Posted before QML is up,
/// it waits and runs once the registry is created.
fn post(f: impl FnOnce(Pin<&mut qobject::Windows>) + Send + 'static) {
    let thread = {
        let mut r = registry();
        match &r.thread {
            Some(t) => t.clone(),
            None => {
                r.deferred.push(Box::new(f));
                return;
            }
        }
    };
    let _ = thread.queue(f);
}

/// Ask for a window. Any thread. The process stays up until the window has taken it.
pub fn open(request: OpenRequest) {
    let trimmer = matches!(request, OpenRequest::Trimmer(_));
    let id = {
        let mut r = registry();
        let id = r.next;
        r.next += 1;
        r.pending.insert(id, (request, JobGuard::start()));
        id
    };
    // Tell QML to create the window request `id` is for.
    post(move |w| {
        if trimmer {
            w.open_trimmer(id);
        } else {
            w.open_editor(id);
        }
    });
}

pub fn open_trimmer(path: PathBuf) {
    open(OpenRequest::Trimmer(TrimmerInput { path }));
}

pub fn open_editor(input: EditorInput) {
    open(OpenRequest::Editor(input));
}

/// A session takes its request.
pub fn take(id: i32) -> Option<OpenRequest> {
    registry().pending.remove(&id).map(|(request, _)| request)
}

/// Open Settings at `section` (`None`: where it was). Any thread.
pub fn open_settings(section: Option<SettingsSection>) {
    let section = section.map_or("", |s| s.id());
    // Like `open`: an idle check queued before this must not end the process first.
    // The window registers itself while `show_settings` is handled.
    let guard = JobGuard::start();
    post(move |w| {
        w.show_settings(QString::from(section));
        drop(guard);
    });
}

/// Show `pin` in a pinned image window. GUI thread.
pub fn open_pin(pin: crate::pins::Pin) {
    let id = crate::pins::add(pin);
    post(move |mut w| {
        w.as_mut().open_pinned(id);
        w.windows_changed();
    });
}

/// A session finished a capture (Quick access and History were updated): tell QML.
pub fn capture_finished() {
    post(|w| w.captures_changed());
}

impl cxx_qt::Initialize for qobject::Windows {
    fn initialize(self: Pin<&mut Self>) {
        let thread = self.qt_thread();
        let deferred = {
            let mut r = registry();
            r.thread = Some(thread.clone());
            std::mem::take(&mut r.deferred)
        };
        for f in deferred {
            let _ = thread.queue(f);
        }
    }
}

impl qobject::Windows {
    fn open_file(mut self: Pin<&mut Self>, path: QString) -> bool {
        let path = PathBuf::from(path.to_string());
        let Some(frame) = native::load_image(&path) else {
            eprintln!("recap: could not open {} as an image", path.display());
            let name = captures::file_name(&path);
            self.as_mut()
                .say(Toast::error(format!("Could not open {name}")));
            return false;
        };
        let name = captures::file_name(&path);
        open_editor(EditorInput {
            frame: Arc::new(frame),
            name,
        });
        true
    }

    fn window_opened(mut self: Pin<&mut Self>) {
        self.as_mut().rust_mut().open += 1;
        self.windows_changed();
    }

    fn window_closed(mut self: Pin<&mut Self>) {
        let n = (self.open - 1).max(0);
        self.as_mut().rust_mut().open = n;
        self.windows_changed();
    }

    fn open_video(mut self: Pin<&mut Self>, path: QString) -> bool {
        let path = PathBuf::from(path.to_string());
        if !path.is_file() {
            eprintln!("recap: {} is not a file", path.display());
            self.as_mut().say(Toast::error("Could not open that video"));
            return false;
        }
        open_trimmer(path);
        true
    }

    fn open_settings(self: Pin<&mut Self>, section: QString) {
        self.show_settings(section);
    }

    fn settings_opened(mut self: Pin<&mut Self>) {
        self.as_mut().rust_mut().settings = true;
        self.windows_changed();
    }

    fn settings_closed(mut self: Pin<&mut Self>) {
        self.as_mut().rust_mut().settings = false;
        self.windows_changed();
    }

    fn set_input_region(&self, object_name: &QString, x: f64, y: f64, w: f64, h: f64) {
        native::set_input_region(
            object_name,
            x.floor() as i32,
            y.floor() as i32,
            w.ceil() as i32,
            h.ceil() as i32,
        );
    }

    fn set_passthrough(&self, object_name: &QString, on: bool) {
        native::set_input_passthrough(object_name, on);
    }

    fn set_shape(&self, object_name: &QString, rects: &QString) {
        native::set_window_shape(object_name, rects);
    }

    fn set_keyboard(&self, object_name: &QString, keyboard: bool) {
        native::set_layer_keyboard_mode(object_name, i32::from(keyboard));
    }

    fn set_keyboard_mode(&self, object_name: &QString, mode: i32) {
        native::set_layer_keyboard_mode(object_name, mode);
    }

    fn pin_info(&self, id: i32) -> QString {
        let Some(p) = crate::pins::get(id) else {
            return QString::default();
        };
        QString::from(&format!(
            r#"{{"screen":{},"x":{},"y":{},"width":{},"height":{}}}"#,
            p.screen, p.x, p.y, p.width, p.height
        ))
    }

    fn place_pin(&self, object_name: &QString, x: i32, y: i32) -> bool {
        native::setup_layer_pinned(object_name, x, y)
    }

    fn move_pin(&self, object_name: &QString, x: i32, y: i32) {
        native::move_layer_window(object_name, x, y);
    }

    fn place_pin_drag(&self, object_name: &QString) -> bool {
        native::setup_layer_pin_drag(object_name)
    }

    fn pin_closed(self: Pin<&mut Self>, id: i32) {
        crate::pins::remove(id);
        self.windows_changed();
    }

    /// Open windows keep a non-resident process alive; the last one closing may end it.
    fn windows_changed(self: Pin<&mut Self>) {
        let n = self.open + i32::from(self.settings) + crate::pins::count() as i32;
        native::set_editors_open(n);
        if n == 0 {
            native::quit_when_idle();
        }
    }
}

/// Run `f` on the GUI thread (where the controller lives). Any thread; see [`post`].
pub fn on_gui_thread(f: impl FnOnce() + Send + 'static) {
    post(move |_| f());
}
