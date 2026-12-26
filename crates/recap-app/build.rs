use std::path::{Path, PathBuf};

use cxx_qt_build::{CxxQtBuilder, QmlFile, QmlModule};
use qt_build_utils::{QResource, QResourceFile, QResources};

const QML_FILES: &[&str] = &[
    "qml/Main.qml",
    "qml/dev/GrabScene.qml",
    "qml/components/Icon.qml",
    "qml/components/IconButton.qml",
    "qml/components/Kbd.qml",
    "qml/components/Toast.qml",
    "qml/components/DimMask.qml",
    "qml/components/HintBar.qml",
    "qml/components/SizeLabel.qml",
    "qml/components/CaptureCard.qml",
    "qml/components/Btn.qml",
    "qml/components/SectionLabel.qml",
    "qml/components/SidePanelSection.qml",
    "qml/quickaccess/QuickAccessWindow.qml",
    "qml/history/HistorySheet.qml",
    "qml/capture/CaptureMenu.qml",
    "qml/capture/OverlayWindow.qml",
    "qml/capture/OcrMode.qml",
    "qml/capture/ColourPickMode.qml",
    "qml/recording/RecordMode.qml",
    "qml/recording/ControlBar.qml",
    "qml/scroll/ScrollMode.qml",
    "qml/capture/AreaChoice.qml",
    "qml/scroll/ScrollToolbar.qml",
    "qml/scroll/ScrollPreviewPanel.qml",
    "qml/screenshot/CaptureTool.qml",
    "qml/screenshot/CaptureToolbar.qml",
    "qml/components/AnnotationTools.qml",
    "qml/components/StylePopover.qml",
    "qml/components/TextEditor.qml",
    "qml/editor/EditorWindow.qml",
    "qml/editor/BeautifyPanel.qml",
    "qml/components/Seg.qml",
    "qml/components/Toggle.qml",
    "qml/components/GifPopover.qml",
    "qml/components/HoverVideo.qml",
    "qml/trimmer/TrimmerWindow.qml",
    "qml/trimmer/Timeline.qml",
    "qml/trimmer/TrimPanel.qml",
    "qml/trimmer/ExportDialog.qml",
    "qml/components/Logo.qml",
    "qml/components/TopBar.qml",
    "qml/components/Select.qml",
    "qml/settings/SettingsWindow.qml",
    "qml/settings/SettingsSection.qml",
    "qml/settings/SettingsRow.qml",
    "qml/settings/KeyRecorder.qml",
    "qml/pins/PinnedWindow.qml",
    "qml/pins/PinBody.qml",
    "qml/pins/PinDragLayer.qml",
];
const QML_SINGLETONS: &[&str] = &["qml/theme/Theme.qml", "qml/settings/Prefs.qml"];

// All bridges must sit in one directory (cxx-qt-build, QTBUG-93443).
const BRIDGES: &[&str] = &[
    "src/bridge/annotation_canvas.rs",
    "src/bridge/capture_thumb.rs",
    "src/bridge/daemon.rs",
    "src/bridge/editor_session.rs",
    "src/bridge/gifs.rs",
    "src/bridge/trimmer.rs",
    "src/bridge/quick_access.rs",
    "src/bridge/frozen_screen.rs",
    "src/bridge/scroll_preview.rs",
    "src/bridge/history.rs",
    "src/bridge/loupe.rs",
    "src/bridge/overlay.rs",
    "src/bridge/settings.rs",
    "src/bridge/native.rs",
    "src/bridge/windows.rs",
];

fn main() {
    let manifest = PathBuf::from(std::env::var("CARGO_MANIFEST_DIR").unwrap());
    let out_dir = PathBuf::from(std::env::var("OUT_DIR").unwrap());

    let qml_files = QML_FILES.iter().map(|f| QmlFile::from(*f)).chain(
        QML_SINGLETONS
            .iter()
            .map(|f| QmlFile::from(*f).singleton(true)),
    );

    let mut builder = CxxQtBuilder::new_qml_module(QmlModule::new("Recap").qml_files(qml_files))
        // Export headers from cpp/ only. The default (the whole crate) makes cxx-qt-build watch
        // every directory, so any edit in the crate reran this script (C++, moc, qmlcachegen).
        .crate_include_root(Some("cpp".to_owned()))
        .qt_module("Gui")
        .qt_module("Quick")
        .qt_module("QuickControls2")
        .qt_module("Svg")
        .qrc_resources(QResources::new().resource(icon_resources(
            &manifest.join("../../assets/icons"),
            &out_dir,
        )))
        .cpp_file("cpp/native.cpp")
        // Window placement: layer shell and X11, or topmost windows on Windows.
        .cpp_file(if std::env::var_os("CARGO_CFG_WINDOWS").is_some() {
            "cpp/native_win32.cpp"
        } else {
            "cpp/native_linux.cpp"
        })
        .files(BRIDGES);
    if std::env::var_os("CARGO_CFG_WINDOWS").is_some() {
        // native_win32.cpp calls user32 itself (capture exclusion, click-through).
        println!("cargo::rustc-link-lib=dylib=user32");
    }
    if std::env::var("CARGO_CFG_TARGET_ENV").as_deref() == Ok("msvc") {
        // qmlcachegen turns the QML's strings into C++ literals, and MSVC reads a source
        // without a byte-order mark in the 8-bit code page: "…" would show as "â€¦".
        // SAFETY: only adds a compiler flag to the C++ build.
        builder = unsafe {
            builder.cc_builder(|cc| {
                cc.flag("/utf-8");
            })
        };
        // The app manifest: UTF-8 as the 8-bit code page, for Tesseract's paths.
        let path = manifest.join("recap.manifest");
        println!("cargo::rerun-if-changed={}", path.display());
        println!("cargo::rustc-link-arg-bins=/MANIFEST:EMBED");
        println!(
            "cargo::rustc-link-arg-bins=/MANIFESTINPUT:{}",
            path.display()
        );
    }
    layer_shell(builder).build();
}

/// Link LayerShellQt when the dev shell points at it (shell.nix). Without it, Quick access
/// falls back to an ordinary frameless window.
fn layer_shell(builder: CxxQtBuilder) -> CxxQtBuilder {
    if std::env::var_os("CARGO_CFG_WINDOWS").is_some() {
        return builder;
    }
    println!("cargo::rerun-if-env-changed=LAYER_SHELL_QT_INCLUDE");
    println!("cargo::rerun-if-env-changed=LAYER_SHELL_QT_LIB");
    let (Some(include), Some(lib)) = (
        std::env::var_os("LAYER_SHELL_QT_INCLUDE"),
        std::env::var_os("LAYER_SHELL_QT_LIB"),
    ) else {
        println!("cargo::warning=LayerShellQt not found: Quick access uses a normal window");
        return builder;
    };
    println!(
        "cargo::rustc-link-search=native={}",
        PathBuf::from(&lib).display()
    );
    println!("cargo::rustc-link-lib=dylib=LayerShellQtInterface");
    // SAFETY: only adds an include path and a define to the C++ build.
    unsafe {
        builder.cc_builder(move |cc| {
            cc.include(&include);
            cc.define("RECAP_LAYER_SHELL", None);
        })
    }
}

/// Icons from `assets/icons` (ported from docs/01-design/ui.js).
///
/// Each SVG is served at `qrc:/icons/<name>.svg`. `qrc:/icons/icons.js` maps each name to
/// the SVG's inner markup, so `Icon.qml` can build a tinted SVG without a shader (shaders
/// do not run on the software renderer).
fn icon_resources(dir: &Path, out_dir: &Path) -> QResource {
    println!("cargo::rerun-if-changed={}", dir.display());

    let mut paths: Vec<PathBuf> = std::fs::read_dir(dir)
        .unwrap_or_else(|e| panic!("{}: {e}", dir.display()))
        .filter_map(Result::ok)
        .map(|e| e.path())
        .filter(|p| p.extension().is_some_and(|x| x == "svg"))
        .collect();
    paths.sort();

    let mut resource = QResource::new().prefix("/icons");
    let mut js = String::from(
        ".pragma library\n// Generated by build.rs from assets/icons.\nvar markup = {\n",
    );
    for path in paths {
        let file_name = path.file_name().unwrap().to_string_lossy().into_owned();
        let stem = file_name.trim_end_matches(".svg").to_owned();
        let svg = std::fs::read_to_string(&path).unwrap();
        let inner = svg
            .split_once('>')
            .and_then(|(_, rest)| rest.trim_end().strip_suffix("</svg>"))
            .unwrap_or_else(|| panic!("unexpected SVG layout in {}", path.display()));
        js.push_str(&format!("    {stem:?}: {inner:?},\n"));
        resource = resource.file(QResourceFile::new(&path).alias(file_name));
    }
    js.push_str("};\n");

    // qt-build-utils watches every qrc file, this one included. Rewriting it unchanged would
    // make it newer than this script's last run, so every build would rerun the script.
    let js_path = out_dir.join("icons.js");
    if std::fs::read_to_string(&js_path).ok().as_deref() != Some(js.as_str()) {
        std::fs::write(&js_path, js).unwrap();
    }
    resource.file(QResourceFile::new(&js_path).alias("icons.js"))
}
