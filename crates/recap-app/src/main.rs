//! Recap: screenshot, screen recording and annotation tool for Linux.

mod bridge;
mod context;

use cxx_qt_lib::{QGuiApplication, QQmlApplicationEngine, QString, QUrl};

const USAGE: &str = "\
Usage: recap [COMMAND]

Commands:
  (none)      open the Recap window
  help        show this help
  version     show the version";

fn main() {
    let mut args = std::env::args().skip(1);
    match args.next().as_deref() {
        None => {}
        // Dev only: render the first window to a PNG and quit (read by Main.qml).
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

    context::install(context::AppContext::new());

    let mut app = QGuiApplication::new();
    if let Some(mut app) = app.as_mut() {
        app.as_mut().set_application_name(&QString::from("Recap"));
        app.as_mut()
            .set_application_version(&QString::from(env!("CARGO_PKG_VERSION")));
        QGuiApplication::set_desktop_file_name(&QString::from("recap"));
    }

    let mut engine = QQmlApplicationEngine::new();
    if let Some(mut engine) = engine.as_mut() {
        // A broken QML file would otherwise leave a windowless process running.
        engine
            .as_mut()
            .on_object_creation_failed(|_, url| {
                eprintln!("recap: could not load {url}");
                std::process::exit(1);
            })
            .release();
        engine.load(&QUrl::from("qrc:/qt/qml/Recap/qml/Main.qml"));
    }

    let code = app.as_mut().map(|app| app.exec()).unwrap_or(1);
    std::process::exit(code);
}
