//! `Daemon` QML singleton: where commands from D-Bus and global shortcuts reach QML
//! (Main.qml runs them). Commands that arrive before QML is loaded wait here.

use std::pin::Pin;
use std::sync::Mutex;

use cxx_qt::{CxxQtThread, Threading};
use cxx_qt_lib::QString;

use crate::context;
use crate::daemon::Command;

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
        /// Running as the resident service (not a dev `--grab` run).
        #[qproperty(bool, resident, READ, CONSTANT)]
        type Daemon = super::DaemonRust;

        /// Run `name` (`capture`, `history`, `edit`, `trim`, `settings`, `quit`) with `arg`.
        #[qsignal]
        fn command(self: Pin<&mut Daemon>, name: QString, arg: QString);

        /// A problem found at start-up to show once (e.g. a broken settings file), or empty.
        #[qinvokable]
        fn take_startup_warning(self: &Daemon) -> QString;

        /// Settings is recording a shortcut: release Recap's global shortcuts meanwhile, so
        /// the keys reach it.
        #[qinvokable]
        fn pause_shortcuts(self: &Daemon, paused: bool);
    }

    impl cxx_qt::Threading for Daemon {}
    impl cxx_qt::Initialize for Daemon {}
}

#[derive(Default)]
pub struct DaemonRust {
    resident: bool,
}

struct Gate {
    thread: Option<CxxQtThread<qobject::Daemon>>,
    pending: Vec<Command>,
}

static GATE: Mutex<Gate> = Mutex::new(Gate {
    thread: None,
    pending: Vec::new(),
});

static RESIDENT: std::sync::atomic::AtomicBool = std::sync::atomic::AtomicBool::new(false);

/// Set before QML loads: this process is the daemon.
pub fn set_resident() {
    RESIDENT.store(true, std::sync::atomic::Ordering::Relaxed);
}

/// Run `cmd` on the GUI thread, now or once QML is up. Any thread.
pub fn deliver(cmd: Command) {
    let thread = {
        let mut g = GATE.lock().unwrap_or_else(|e| e.into_inner());
        match &g.thread {
            Some(t) => t.clone(),
            None => {
                g.pending.push(cmd);
                return;
            }
        }
    };
    let _ = thread.queue(move |d| emit(d, cmd));
}

fn emit(d: Pin<&mut qobject::Daemon>, cmd: Command) {
    let (name, arg) = cmd.to_qml();
    d.command(QString::from(name), QString::from(&arg));
}

impl cxx_qt::Initialize for qobject::Daemon {
    fn initialize(mut self: Pin<&mut Self>) {
        use cxx_qt::CxxQtType;
        self.as_mut().rust_mut().resident = RESIDENT.load(std::sync::atomic::Ordering::Relaxed);
        let thread = self.qt_thread();
        let pending = {
            let mut g = GATE.lock().unwrap_or_else(|e| e.into_inner());
            g.thread = Some(thread.clone());
            std::mem::take(&mut g.pending)
        };
        // Queued: QML connects to `command` after the singleton is created.
        for cmd in pending {
            let _ = thread.queue(move |d| emit(d, cmd));
        }
    }
}

impl qobject::Daemon {
    fn pause_shortcuts(&self, paused: bool) {
        crate::shortcuts::set_paused(paused);
    }

    fn take_startup_warning(&self) -> QString {
        let warning = context::get()
            .startup_warning
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .take();
        QString::from(warning.as_deref().unwrap_or_default())
    }
}

/// This process is the daemon (it never quits because nothing is on screen).
pub fn is_resident() -> bool {
    RESIDENT.load(std::sync::atomic::Ordering::Relaxed)
}
