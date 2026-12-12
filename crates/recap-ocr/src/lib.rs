//! Grab text (FEATURES › 01 › Grab text): recognise the text in a region of a frozen
//! screen with Tesseract.
//!
//! A thin wrapper over Tesseract's C API (`tesseract/capi.h`). Results come back as
//! Tesseract's TSV, which [`parse_tsv`] turns into lines with boxes, so the interesting part
//! is plain Rust and testable without Tesseract. Blocking: call from a worker thread.

use std::ffi::{CStr, CString, c_char, c_int, c_uchar};
use std::path::{Path, PathBuf};

use recap_core::{Frame, PxRect};

#[derive(Debug, thiserror::Error)]
pub enum OcrError {
    #[error("nothing to read: the region is empty")]
    EmptyRegion,
    #[error("no language selected")]
    NoLanguage,
    #[error(
        "Tesseract could not load the language data for {0} (TESSDATA_PREFIX, or tessdata beside Recap?)"
    )]
    Init(String),
    #[error("Tesseract could not read the image")]
    Recognise,
}

/// One recognised line, in the frame's pixels.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct OcrLine {
    pub rect: PxRect,
    pub text: String,
}

#[derive(Debug, Clone, PartialEq, Eq, Default)]
pub struct OcrResult {
    pub lines: Vec<OcrLine>,
    /// Lines joined with newlines.
    pub text: String,
    pub words: usize,
    /// Badge for the results panel, e.g. `EN` or `EN+DE`.
    pub language: String,
}

impl OcrResult {
    pub fn is_empty(&self) -> bool {
        self.lines.is_empty()
    }
}

/// Small screen text reads much better scaled up.
const UPSCALE_BELOW: u32 = 1600;

/// Read the text in `region` of `frame`. `languages` are Tesseract codes (`eng`, `deu`…).
pub fn recognise(
    frame: &Frame,
    region: PxRect,
    languages: &[String],
) -> Result<OcrResult, OcrError> {
    let crop = frame.crop(region).ok_or(OcrError::EmptyRegion)?;
    if languages.is_empty() {
        return Err(OcrError::NoLanguage);
    }
    let scale = if crop.width().max(crop.height()) < UPSCALE_BELOW {
        2
    } else {
        1
    };
    let (gray, w, h) = grayscale(&crop, scale);
    let lang = languages.join("+");
    let tsv = run_tesseract(&gray, w, h, &lang, data_dir().as_deref())?;
    let lines = parse_tsv(&tsv, scale as f64, region.x, region.y);
    Ok(result_from(lines, languages))
}

fn result_from(lines: Vec<OcrLine>, languages: &[String]) -> OcrResult {
    let text = lines
        .iter()
        .map(|l| l.text.as_str())
        .collect::<Vec<_>>()
        .join("\n");
    let words = text.split_whitespace().count();
    OcrResult {
        lines,
        text,
        words,
        language: badge(languages),
    }
}

/// `EN`, `DE`, `EN+FR`…: ISO 639-1 for common Tesseract codes, else the code itself.
pub fn badge(languages: &[String]) -> String {
    languages
        .iter()
        .map(|l| {
            let short = match l.as_str() {
                "eng" => "en",
                "deu" => "de",
                "fra" => "fr",
                "spa" => "es",
                "ita" => "it",
                "por" => "pt",
                "nld" => "nl",
                "pol" => "pl",
                "rus" => "ru",
                "ukr" => "uk",
                "ces" => "cs",
                "swe" => "sv",
                "dan" => "da",
                "nor" => "no",
                "fin" => "fi",
                "tur" => "tr",
                "jpn" => "ja",
                "kor" => "ko",
                "chi_sim" | "chi_tra" => "zh",
                other => other,
            };
            short.to_uppercase()
        })
        .collect::<Vec<_>>()
        .join("+")
}

/// Where the language data is: `TESSDATA_PREFIX`, else `tessdata` beside the program (the
/// Windows installer puts it there). `None`: neither, so Tesseract looks in its built-in place.
///
/// Tesseract is told the folder rather than left to read `TESSDATA_PREFIX` itself: on Windows
/// it reads the C runtime's copy of the environment, which a value set later does not reach.
pub fn data_dir() -> Option<PathBuf> {
    choose_data_dir(
        std::env::var_os("TESSDATA_PREFIX"),
        std::env::current_exe()
            .ok()
            .and_then(|e| Some(e.parent()?.join("tessdata"))),
    )
}

fn choose_data_dir(prefix: Option<std::ffi::OsString>, beside: Option<PathBuf>) -> Option<PathBuf> {
    match prefix {
        Some(p) if !p.is_empty() => Some(PathBuf::from(p)),
        _ => beside.filter(|b| b.is_dir()),
    }
}

/// Language codes with data installed in [`data_dir`] (for Settings › Text & colour).
pub fn installed_languages() -> Vec<String> {
    let Some(dir) = data_dir() else {
        return Vec::new();
    };
    let Ok(entries) = std::fs::read_dir(&dir) else {
        return Vec::new();
    };
    let mut langs: Vec<String> = entries
        .filter_map(|e| {
            let name = e.ok()?.file_name().to_string_lossy().into_owned();
            let code = name.strip_suffix(".traineddata")?;
            // Orientation and script detection, not a language.
            (code != "osd" && code != "equ").then(|| code.to_owned())
        })
        .collect();
    langs.sort();
    langs
}

/// The name Settings shows for a Tesseract language code (`chi_sim` → `Chinese (Simpl.)`).
pub fn language_name(code: &str) -> String {
    let name = match code {
        "eng" => "English",
        "deu" => "German",
        "fra" => "French",
        "spa" => "Spanish",
        "ita" => "Italian",
        "por" => "Portuguese",
        "nld" => "Dutch",
        "pol" => "Polish",
        "rus" => "Russian",
        "ukr" => "Ukrainian",
        "ces" => "Czech",
        "swe" => "Swedish",
        "dan" => "Danish",
        "nor" => "Norwegian",
        "fin" => "Finnish",
        "tur" => "Turkish",
        "jpn" => "Japanese",
        "kor" => "Korean",
        "chi_sim" => "Chinese (Simpl.)",
        "chi_tra" => "Chinese (Trad.)",
        "ara" => "Arabic",
        "heb" => "Hebrew",
        "hin" => "Hindi",
        "ell" => "Greek",
        "hun" => "Hungarian",
        "ron" => "Romanian",
        "vie" => "Vietnamese",
        "tha" => "Thai",
        other => other,
    };
    name.to_owned()
}

/// 8-bit luminance, upscaled `scale`× by repeating pixels.
fn grayscale(frame: &Frame, scale: u32) -> (Vec<u8>, u32, u32) {
    let (w, h) = (frame.width(), frame.height());
    let (ow, oh) = (w * scale, h * scale);
    let data = frame.data();
    let mut out = Vec::with_capacity((ow * oh) as usize);
    for y in 0..oh {
        let sy = (y / scale) as usize;
        for x in 0..ow {
            let i = sy * frame.stride() + (x / scale) as usize * 4;
            let (r, g, b) = (data[i] as u32, data[i + 1] as u32, data[i + 2] as u32);
            out.push(((r * 299 + g * 587 + b * 114) / 1000) as u8);
        }
    }
    (out, ow, oh)
}

/// Words from Tesseract's TSV, grouped into lines. Boxes are divided by `scale` and moved by
/// (`dx`, `dy`) back into the frame's pixels.
///
/// TSV columns: level, page, block, par, line, word, left, top, width, height, conf, text.
/// Level 5 rows are words; empty words and those with negative confidence are skipped.
pub fn parse_tsv(tsv: &str, scale: f64, dx: i32, dy: i32) -> Vec<OcrLine> {
    struct Acc {
        key: (u32, u32, u32, u32),
        x0: i32,
        y0: i32,
        x1: i32,
        y1: i32,
        words: Vec<String>,
    }
    let mut lines: Vec<Acc> = Vec::new();
    for row in tsv.lines() {
        let cols: Vec<&str> = row.split('\t').collect();
        if cols.len() < 12 || cols[0] != "5" {
            continue;
        }
        let num = |i: usize| cols[i].trim().parse::<i64>().ok();
        let conf: f64 = cols[10].trim().parse().unwrap_or(-1.0);
        let text = cols[11..].join("\t").trim().to_owned();
        if text.is_empty() || conf < 0.0 {
            continue;
        }
        let (Some(page), Some(block), Some(par), Some(line)) = (num(1), num(2), num(3), num(4))
        else {
            continue;
        };
        let (Some(l), Some(t), Some(w), Some(h)) = (num(6), num(7), num(8), num(9)) else {
            continue;
        };
        let key = (page as u32, block as u32, par as u32, line as u32);
        let (x0, y0, x1, y1) = (l as i32, t as i32, (l + w) as i32, (t + h) as i32);
        match lines.last_mut() {
            Some(acc) if acc.key == key => {
                acc.x0 = acc.x0.min(x0);
                acc.y0 = acc.y0.min(y0);
                acc.x1 = acc.x1.max(x1);
                acc.y1 = acc.y1.max(y1);
                acc.words.push(text);
            }
            _ => lines.push(Acc {
                key,
                x0,
                y0,
                x1,
                y1,
                words: vec![text],
            }),
        }
    }
    let s = |v: i32| (v as f64 / scale).round() as i32;
    lines
        .into_iter()
        .map(|a| {
            let (x0, y0, x1, y1) = (s(a.x0), s(a.y0), s(a.x1), s(a.y1));
            OcrLine {
                rect: PxRect::new(
                    x0 + dx,
                    y0 + dy,
                    (x1 - x0).max(0) as u32,
                    (y1 - y0).max(0) as u32,
                ),
                text: a.words.join(" "),
            }
        })
        .collect()
}

// ----- Tesseract C API --------------------------------------------------------------------

#[repr(C)]
struct TessBaseAPI {
    _private: [u8; 0],
}

const PSM_AUTO: c_int = 3;

#[cfg(windows)]
const NULL_DEVICE: &CStr = c"NUL";
#[cfg(not(windows))]
const NULL_DEVICE: &CStr = c"/dev/null";

unsafe extern "C" {
    fn TessBaseAPICreate() -> *mut TessBaseAPI;
    fn TessBaseAPIDelete(handle: *mut TessBaseAPI);
    fn TessBaseAPIInit3(
        handle: *mut TessBaseAPI,
        datapath: *const c_char,
        language: *const c_char,
    ) -> c_int;
    fn TessBaseAPISetVariable(
        handle: *mut TessBaseAPI,
        name: *const c_char,
        value: *const c_char,
    ) -> c_int;
    fn TessBaseAPISetPageSegMode(handle: *mut TessBaseAPI, mode: c_int);
    fn TessBaseAPISetImage(
        handle: *mut TessBaseAPI,
        imagedata: *const c_uchar,
        width: c_int,
        height: c_int,
        bytes_per_pixel: c_int,
        bytes_per_line: c_int,
    );
    fn TessBaseAPISetSourceResolution(handle: *mut TessBaseAPI, ppi: c_int);
    fn TessBaseAPIRecognize(handle: *mut TessBaseAPI, monitor: *mut std::ffi::c_void) -> c_int;
    fn TessBaseAPIGetTsvText(handle: *mut TessBaseAPI, page_number: c_int) -> *mut c_char;
    fn TessDeleteText(text: *const c_char);
    fn TessBaseAPIEnd(handle: *mut TessBaseAPI);
}

/// Owns a `TessBaseAPI` handle.
struct Api(*mut TessBaseAPI);

impl Drop for Api {
    fn drop(&mut self) {
        // SAFETY: the handle came from TessBaseAPICreate and is dropped once.
        unsafe {
            TessBaseAPIEnd(self.0);
            TessBaseAPIDelete(self.0);
        }
    }
}

fn run_tesseract(
    gray: &[u8],
    w: u32,
    h: u32,
    lang: &str,
    data: Option<&Path>,
) -> Result<String, OcrError> {
    let lang_c = CString::new(lang).map_err(|_| OcrError::Init(lang.into()))?;
    // Tesseract takes 8-bit paths: UTF-8 here, and on Windows too, where the app manifest makes
    // UTF-8 the code page. A path that is not Unicode is left to Tesseract's own default.
    let data_c = data.and_then(|d| CString::new(d.to_str()?).ok());
    // SAFETY: plain C calls on a handle we own; `gray` outlives the recognition, which
    // happens before this function returns; the TSV string is copied and then freed by
    // Tesseract.
    unsafe {
        let handle = TessBaseAPICreate();
        if handle.is_null() {
            return Err(OcrError::Init(lang.into()));
        }
        let api = Api(handle);
        let data_ptr = data_c.as_ref().map_or(std::ptr::null(), |d| d.as_ptr());
        if TessBaseAPIInit3(api.0, data_ptr, lang_c.as_ptr()) != 0 {
            return Err(OcrError::Init(lang.into()));
        }
        // Keep Tesseract's diagnostics out of our stderr.
        TessBaseAPISetVariable(api.0, c"debug_file".as_ptr(), NULL_DEVICE.as_ptr());
        TessBaseAPISetPageSegMode(api.0, PSM_AUTO);
        TessBaseAPISetImage(api.0, gray.as_ptr(), w as c_int, h as c_int, 1, w as c_int);
        // Screen text at 2× is roughly print at 300 dpi; it also avoids a warning.
        TessBaseAPISetSourceResolution(api.0, 300);
        if TessBaseAPIRecognize(api.0, std::ptr::null_mut()) != 0 {
            return Err(OcrError::Recognise);
        }
        let tsv = TessBaseAPIGetTsvText(api.0, 0);
        if tsv.is_null() {
            return Err(OcrError::Recognise);
        }
        let text = CStr::from_ptr(tsv).to_string_lossy().into_owned();
        TessDeleteText(tsv);
        Ok(text)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    const TSV: &str = "level\tpage_num\tblock_num\tpar_num\tline_num\tword_num\tleft\ttop\twidth\theight\tconf\ttext
1\t1\t0\t0\t0\t0\t0\t0\t400\t100\t-1\t
4\t1\t1\t1\t1\t0\t10\t20\t200\t30\t-1\t
5\t1\t1\t1\t1\t1\t10\t20\t80\t30\t96.1\tHello
5\t1\t1\t1\t1\t2\t100\t22\t110\t28\t95.0\tworld
5\t1\t1\t1\t1\t3\t220\t22\t10\t28\t-1\t
5\t1\t1\t1\t2\t1\t10\t60\t60\t30\t91.0\tSecond
5\t1\t2\t1\t1\t1\t300\t60\t40\t30\t90.0\t42
";

    #[test]
    fn words_become_lines() {
        let lines = parse_tsv(TSV, 1.0, 0, 0);
        assert_eq!(lines.len(), 3);
        assert_eq!(lines[0].text, "Hello world");
        assert_eq!(lines[0].rect, PxRect::new(10, 20, 200, 30));
        assert_eq!(lines[1].text, "Second");
        assert_eq!(lines[2].text, "42", "another block is another line");
    }

    #[test]
    fn boxes_come_back_to_frame_pixels() {
        let lines = parse_tsv(TSV, 2.0, 100, 50);
        assert_eq!(lines[0].rect, PxRect::new(105, 60, 100, 15));
    }

    #[test]
    fn result_counts_words_and_lines() {
        let r = result_from(parse_tsv(TSV, 1.0, 0, 0), &["eng".into()]);
        assert_eq!(r.text, "Hello world\nSecond\n42");
        assert_eq!(r.words, 4);
        assert_eq!(r.language, "EN");
        assert!(result_from(Vec::new(), &["eng".into()]).is_empty());
    }

    #[test]
    fn data_dir_prefers_the_variable_then_the_folder_beside_recap() {
        let dir = tempfile::tempdir().unwrap();
        let beside = dir.path().join("tessdata");
        let var = Some(std::ffi::OsString::from("D:\\data"));
        assert_eq!(
            choose_data_dir(var, Some(beside.clone())),
            Some("D:\\data".into())
        );
        assert_eq!(
            choose_data_dir(Some("".into()), Some(beside.clone())),
            None,
            "not there"
        );
        std::fs::create_dir(&beside).unwrap();
        assert_eq!(choose_data_dir(None, Some(beside.clone())), Some(beside));
        assert_eq!(choose_data_dir(None, None), None);
    }

    #[test]
    fn badges() {
        assert_eq!(badge(&["eng".into(), "deu".into()]), "EN+DE");
        assert_eq!(badge(&["xyz".into()]), "XYZ");
    }

    #[test]
    fn upscale_doubles_and_greys() {
        let f = Frame::filled(recap_core::PxSize::new(2, 1), [255, 255, 255, 255]);
        let (g, w, h) = grayscale(&f, 2);
        assert_eq!((w, h), (4, 2));
        assert!(g.iter().all(|&v| v == 255));
    }

    #[test]
    fn empty_region_is_an_error() {
        let f = Frame::filled(recap_core::PxSize::new(10, 10), [0; 4]);
        assert!(matches!(
            recognise(&f, PxRect::new(50, 50, 5, 5), &["eng".into()]),
            Err(OcrError::EmptyRegion)
        ));
    }
}
