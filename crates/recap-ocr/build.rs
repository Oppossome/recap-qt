// Link libtesseract (the C API in tesseract/capi.h). The dev shell puts it on the linker
// path; TESSDATA_PREFIX tells it where the language data is at run time.
fn main() {
    println!("cargo::rustc-link-lib=dylib=tesseract");
}
