//! Recap: screenshot, screen recording and annotation tool for Linux.

mod bridge;
mod context;
mod controller;
mod history_jobs;
mod media_jobs;
mod qt_painter;
mod recording;
mod trim;

use bridge::native;

use cxx_qt_lib::{QGuiApplication, QQmlApplicationEngine, QString, QUrl};

const USAGE: &str = "\
Usage: recap [COMMAND]

Commands:
  (none)      freeze the screens and open the capture menu
  history     show the history of past captures
  edit FILE   open an image in the editor
  trim FILE   open a video in the trimmer
  help        show this help
  version     show the version";

fn main() {
    let mut args = std::env::args().skip(1);
    match args.next().as_deref() {
        None | Some("history") => {}
        // Read by Main.qml (Windows.openFile).
        Some("edit") if args.next().is_some() => {}
        Some("edit") => {
            eprintln!("recap: edit needs a file\n\n{USAGE}");
            std::process::exit(2);
        }
        // Read by Main.qml (Windows.openVideo).
        Some("trim") if args.next().is_some() => {}
        Some("trim") => {
            eprintln!("recap: trim needs a file\n\n{USAGE}");
            std::process::exit(2);
        }
        // Dev only: render the first overlay to a PNG and quit (read by Main.qml).
        Some("--grab") if args.next().is_some() => {}
        Some("help" | "-h" | "--help") => {
            println!("{USAGE}");
            return;
        }
        Some("version" | "-V" | "--version") => {
            println!("recap {}", env!("CARGO_PKG_VERSION"));
            return;
        }
        Some(other) => {
            eprintln!("recap: unknown command '{other}'\n\n{USAGE}");
            std::process::exit(2);
        }
    }

    let ctx = context::install(context::AppContext::new());
    if std::env::var_os("RECAP_DEBUG").is_some() {
        eprintln!("recap: capture backend: {}", ctx.capture.name());
    }

    let mut app = QGuiApplication::new();
    if let Some(mut app) = app.as_mut() {
        app.as_mut().set_application_name(&QString::from("Recap"));
        app.as_mut()
            .set_application_version(&QString::from(env!("CARGO_PKG_VERSION")));
        QGuiApplication::set_desktop_file_name(&QString::from("recap"));
    }
    native::init_application();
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

    let code = app.as_mut().map(|app| app.exec()).unwrap_or(1);
    std::process::exit(code);
}
