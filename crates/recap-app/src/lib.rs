//! Recap: screenshot, screen recording and annotation tool for Linux.
//!
//! `recap daemon` is the resident process; every other command asks it over D-Bus
//! (starting it when needed). See [`daemon`]. The binary (`main.rs`) only calls [`run`]; the
//! library exists so integration tests link the same code (cxx-qt bridges included).

#[cfg_attr(windows, path = "autostart_win32.rs")]
mod autostart;
mod bridge;
mod captures;
mod command;
mod context;
mod controller;
#[cfg_attr(windows, path = "instance.rs")]
mod daemon;
#[cfg_attr(windows, path = "file_manager_win32.rs")]
mod file_manager;
mod history_jobs;
#[cfg(target_os = "linux")]
mod install;
mod live_select;
mod media_jobs;
mod pins;
mod qt_painter;
mod recording;
#[cfg(windows)]
#[path = "registry_win32.rs"]
mod registry;
mod scroll_worker;
mod scrolling;
mod shape;
mod shortcuts;
mod tray;
mod trim;
#[cfg(windows)]
mod win_keys;
#[cfg_attr(target_os = "linux", path = "window_shape_x11.rs")]
#[cfg_attr(windows, path = "window_shape_win32.rs")]
mod window_shape;
#[cfg(target_os = "linux")]
mod x11_keys;

use bridge::native;

/// Desktop file id, also the app id on Wayland and for the portals, the D-Bus name and
/// the Flatpak.
pub(crate) const APP_ID: &str = "org.recap.Recap";
use command::{Invocation, Sent, USAGE};

use cxx_qt_lib::{QGuiApplication, QQmlApplicationEngine, QString, QUrl};

/// The whole program: parse the arguments, then run a CLI command or the Qt process.
pub fn run() {
    use_portal_dialogs();
    // As a library, the linker would drop the bridges' registration unless something here
    // refers to it (cxx-qt › building a library used by a binary).
    cxx_qt::init_crate!(cxx_qt_lib);
    cxx_qt::init_crate!(recap);
    cxx_qt::init_qml_module!("Recap");
    let args: Vec<String> = std::env::args().skip(1).collect();
    let cwd = std::env::current_dir().unwrap_or_else(|_| "/".into());
    // `first`: a command this process runs itself once it is the resident one.
    let (resident, first) = match command::parse(&args, &cwd) {
        Ok(Invocation::Send(cmd)) => match daemon::send(&cmd) {
            Ok(Sent::Delivered) => return,
            Ok(Sent::RunHere) => (true, Some(cmd)),
            Err(e) => {
                eprintln!("recap: {e}");
                std::process::exit(1);
            }
        },
        Ok(Invocation::Help) => {
            println!("{USAGE}");
            return;
        }
        Ok(Invocation::Version) => {
            println!("recap {}", env!("CARGO_PKG_VERSION"));
            return;
        }
        Ok(Invocation::Daemon) => (true, None),
        // Read by Main.qml.
        Ok(Invocation::Grab) => (false, None),
        Err(e) => {
            eprintln!("recap: {e}\n\n{USAGE}");
            std::process::exit(2);
        }
    };

    let ctx = context::install(context::AppContext::new());
    if std::env::var_os("RECAP_DEBUG").is_some() {
        eprintln!("recap: capture backend: {}", ctx.capture.name());
    }
    if resident {
        // Take the bus name first: a second daemon stops here, before any window.
        if let Err(e) = daemon::serve(&ctx.runtime) {
            eprintln!("recap: {e}");
            std::process::exit(1);
        }
        #[cfg(all(windows, not(debug_assertions)))]
        log_to_file();
    }
    if let Some(cmd) = first {
        // Waits until QML is up.
        bridge::daemon::deliver(cmd);
    }

    let mut app = QGuiApplication::new();
    if let Some(mut app) = app.as_mut() {
        app.as_mut().set_application_name(&QString::from("Recap"));
        app.as_mut()
            .set_application_version(&QString::from(env!("CARGO_PKG_VERSION")));
        QGuiApplication::set_desktop_file_name(&QString::from(APP_ID));
    }
    native::init_application();
    bridge::daemon::set_resident(resident);
    // Text annotations are measured with the font they are drawn in.
    controller::with(|c| c.set_text_measure(qt_painter::qt_measure));

    let mut engine = QQmlApplicationEngine::new();
    if let Some(mut engine) = engine.as_mut() {
        // A broken QML file would otherwise leave a windowless process running.
        engine
            .as_mut()
            .on_object_creation_failed(|_, url| {
                eprintln!("recap: could not load {url}");
                // Queued, so Qt prints the QML errors first.
                native::quit_application(1);
            })
            .release();
        engine.load(&QUrl::from("qrc:/qt/qml/Recap/qml/Main.qml"));
    }
    if resident {
        autostart::follow();
        shortcuts::follow();
        tray::follow();
    }

    let code = app.as_mut().map(|app| app.exec()).unwrap_or(1);
    tray::hide();
    ctx.shutdown();
    std::process::exit(code);
}

/// Make QML's `FileDialog`/`FolderDialog` open the system file chooser.
///
/// Qt only uses a native dialog when the platform theme offers one, and the desktop themes
/// mostly don't for a QGuiApplication (Plasma's needs QApplication; sway etc. have none), so
/// Qt falls back to its own QML-drawn dialog. The `xdgdesktopportal` theme opens the
/// FileChooser portal instead, and keeps the desktop's theme for everything else. Without a
/// FileChooser portal Qt falls back as before. A theme the user chose is left alone.
#[cfg(target_os = "linux")]
fn use_portal_dialogs() {
    if std::env::var_os("QT_QPA_PLATFORMTHEME").is_none_or(|v| v.is_empty()) {
        // SAFETY: first thing in `run`, before any other thread exists.
        unsafe { std::env::set_var("QT_QPA_PLATFORMTHEME", "xdgdesktopportal") };
    }
}

/// Windows has native dialogs.
#[cfg(windows)]
fn use_portal_dialogs() {}

/// Release builds on Windows are GUI programs, without a console: the resident process writes
/// its messages to `recap.log` in Recap's data folder, emptied at each start (docs/03-windows
/// §03 › Log). Only the resident one, so that a second launch leaves the log alone.
#[cfg(all(windows, not(debug_assertions)))]
fn log_to_file() {
    use std::os::windows::io::IntoRawHandle;
    use windows_sys::Win32::System::Console::{STD_ERROR_HANDLE, SetStdHandle};

    let dir = recap_core::naming::data_dir();
    let _ = std::fs::create_dir_all(&dir);
    let Ok(file) = std::fs::File::create(dir.join("recap.log")) else {
        return;
    };
    // SAFETY: a handle this process owns and keeps open until it exits. Rust's stderr writes
    // to whatever handle this names at the time.
    unsafe { SetStdHandle(STD_ERROR_HANDLE, file.into_raw_handle()) };
    native::log_qt_to_stderr();
}
