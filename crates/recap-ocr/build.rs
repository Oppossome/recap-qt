//! Link libtesseract (the C API in tesseract/capi.h).
//!
//! On Linux the dev shell puts it on the linker path, and TESSDATA_PREFIX tells it where the
//! language data is at run time. On Windows RECAP_TESSERACT_LIB names the folder that holds
//! its import library (vcpkg's `lib`).

use std::path::{Path, PathBuf};

fn main() {
    println!("cargo::rerun-if-env-changed=RECAP_TESSERACT_LIB");
    let mut name = "tesseract".to_owned();
    if std::env::var_os("CARGO_CFG_WINDOWS").is_some()
        && let Some(dir) = std::env::var_os("RECAP_TESSERACT_LIB").map(PathBuf::from)
    {
        println!("cargo::rustc-link-search=native={}", dir.display());
        println!("cargo::rerun-if-changed={}", dir.display());
        match import_library(&dir) {
            Some(found) => name = found,
            None => println!(
                "cargo::warning=no tesseract*.lib in {}: linking will fail",
                dir.display()
            ),
        }
    }
    println!("cargo::rustc-link-lib=dylib={name}");
}

/// The library's name there carries its version: `tesseract55.lib`.
fn import_library(dir: &Path) -> Option<String> {
    std::fs::read_dir(dir)
        .ok()?
        .filter_map(|e| e.ok()?.file_name().into_string().ok())
        .filter_map(|f| Some(f.strip_suffix(".lib")?.to_owned()))
        .find(|f| f.starts_with("tesseract"))
}
