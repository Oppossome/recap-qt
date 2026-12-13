//! Where a finished capture goes, whichever screen made it (the capture tool, the Editor,
//! recordings, exports, Quick access and History actions): the clipboard, a file, Quick
//! access and History (architecture §05 › SessionEvent::CaptureFinished).

use std::path::{Path, PathBuf};
use std::sync::Arc;

use cxx_qt_lib::QString;
use recap_core::history::EntryId;
use recap_core::quick_access::{CardId, THUMB_SIZE};
use recap_core::{Capture, Frame, fsutil, naming};

use crate::bridge::{native, quick_access, windows};
use crate::{context, controller, history_jobs};

/// A message for the user, shown by whichever window is up (`toast(text, icon, tone)`).
#[derive(Debug, Clone, PartialEq)]
pub struct Toast {
    pub text: String,
    pub icon: &'static str,
    pub tone: &'static str,
}

impl Toast {
    pub fn ok(text: impl Into<String>, icon: &'static str) -> Self {
        Self {
            text: text.into(),
            icon,
            tone: "ok",
        }
    }

    pub fn info(text: impl Into<String>, icon: &'static str) -> Self {
        Self {
            text: text.into(),
            icon,
            tone: "info",
        }
    }

    pub fn error(text: impl Into<String>) -> Self {
        Self {
            text: text.into(),
            icon: "warn",
            tone: "error",
        }
    }

    /// The capture's file is not where History or Quick access last saw it.
    pub fn missing() -> Self {
        Self::error("File was moved or deleted")
    }
}

// ----- clipboard -------------------------------------------------------------------------------

/// Put `frame` on the clipboard. It stays there after the window that copied it closes.
/// The toast says what happened either way.
pub fn copy_image(frame: &Frame) -> Result<Toast, Toast> {
    if native::set_clipboard_image(frame) {
        native::hold_clipboard();
        Ok(Toast::ok(
            format!("Copied {} to clipboard", frame.size().label()),
            "copy",
        ))
    } else {
        Err(Toast::error("Could not copy to the clipboard"))
    }
}

/// Put a file on the clipboard (recordings and GIFs are copied as files).
pub fn copy_file(path: &Path) -> Toast {
    native::set_clipboard_url(&QString::from(&quick_access::file_url(path)));
    native::hold_clipboard();
    Toast::ok("Copied file to clipboard", "copy")
}

pub fn copy_text(text: &str) {
    native::set_clipboard_text(&QString::from(text));
    native::hold_clipboard();
}

// ----- files -----------------------------------------------------------------------------------

/// Where the next screenshot is saved (Settings › Files). Not taken yet.
pub fn next_screenshot_path() -> PathBuf {
    let files = &context::get().settings.get().files;
    naming::next_path(
        &files.screenshots_path(),
        &files.screenshot_pattern,
        naming::now_local(),
        "png",
    )
}

pub fn file_name(path: &Path) -> String {
    path.file_name()
        .map(|n| n.to_string_lossy().into_owned())
        .unwrap_or_default()
}

/// `path`, or the next free `name (2).png` beside it.
pub fn free_path(path: &Path) -> PathBuf {
    if !path.exists() {
        return path.to_owned();
    }
    let dir = path.parent().unwrap_or(Path::new("."));
    let part = |p: Option<&std::ffi::OsStr>| {
        p.map(|s| s.to_string_lossy().into_owned())
            .unwrap_or_default()
    };
    naming::unique_path(dir, &part(path.file_stem()), &part(path.extension()))
}

/// Write `bytes` (as encoded or read, which may have failed) to `dest`. The error is the
/// toast to show.
pub fn write(dest: &Path, bytes: Result<Vec<u8>, impl std::fmt::Display>) -> Result<u64, Toast> {
    let written = bytes.map_err(|e| e.to_string()).and_then(|b| {
        fsutil::write_atomic(dest, &b)
            .map(|()| b.len() as u64)
            .map_err(|e| e.to_string())
    });
    written.map_err(|e| {
        eprintln!("recap: could not save {}: {e}", dest.display());
        Toast::error(format!("Could not save: {e}"))
    })
}

/// "Saved to ~/Pictures/Recap/…", also printed for scripts.
pub fn saved(dest: &Path) -> Toast {
    let text = format!("Saved to {}", naming::contract_tilde(dest));
    println!("{text}");
    Toast::ok(text, "save")
}

pub fn already_saved(path: &Path) -> Toast {
    Toast::ok(
        format!("Already saved to {}", naming::contract_tilde(path)),
        "save",
    )
}

/// What Done did with an image of `size` (copied, saved to `dest`, or both), for the toast
/// above Quick access, and printed for scripts.
pub fn done(copied: bool, saved: bool, size: &str, dest: &Path) -> Toast {
    let text = match (copied, saved) {
        (true, true) => format!("Copied {size} · saved to {}", naming::contract_tilde(dest)),
        (true, false) => format!("Copied {size} to clipboard"),
        _ => format!("Saved to {}", naming::contract_tilde(dest)),
    };
    println!("{text}");
    Toast::ok(text, if copied { "check" } else { "save" })
}

// ----- Quick access and History ----------------------------------------------------------------

/// A finished capture for Quick access.
pub struct Finished {
    pub capture: Capture,
    /// The file name the card and History show.
    pub name: String,
    /// Where it is saved, or where Save would put it.
    pub path: PathBuf,
    /// Its size on disk, once saved.
    pub bytes: Option<u64>,
    /// A card-sized thumbnail (videos).
    pub thumb: Option<Arc<Frame>>,
    /// Shown above the cards: the window that made the capture is gone by then.
    pub toast: Option<Toast>,
}

/// Show a finished capture in Quick access on `screen`, unless Settings turned that off.
pub fn to_quick_access(f: Finished, screen: usize) -> Option<CardId> {
    if !context::get()
        .settings
        .get()
        .quick_access
        .show_after_capture
    {
        return None;
    }
    let id = controller::with(|c| {
        let (id, pushed_out) = c.add_capture(f.capture, f.name, f.path.clone(), screen);
        quick_access::discard_files(&pushed_out);
        c.quick_mut(|q| {
            if let Some(bytes) = f.bytes {
                q.mark_saved(id, f.path, bytes);
            }
            if let (Some(card), Some(t)) = (q.get_mut(id), f.thumb) {
                card.thumb = Some(t);
            }
        });
        if let Some(t) = f.toast {
            c.push_quick_toast(t);
        }
        id
    });
    // Quick access recounts its cards when it syncs (queued below); the process must not
    // quit as idle before then.
    native::set_cards_shown(true);
    windows::capture_finished();
    Some(id)
}

/// Keep a screenshot in History: always when it was saved (`saved`: where, and its size),
/// when only copied if Settings › History says so. Its Quick access `card` is linked to the
/// entry, so saving from the card later updates it.
pub fn keep_screenshot(
    frame: Arc<Frame>,
    saved: Option<(PathBuf, u64)>,
    name: String,
    card: Option<CardId>,
) {
    if saved.is_none() && !context::get().settings.get().history.keep_copied {
        return;
    }
    history_jobs::add_screenshot(frame, saved, name, move |entry| {
        if let Some(card) = card {
            // The controller lives on the GUI thread.
            windows::on_gui_thread(move || {
                controller::with(|c| c.quick_mut(|q| q.set_history_id(card, entry)));
            });
        }
    });
}

/// A screenshot shown on a card was saved afterwards, to `dest`. Its History `entry`
/// follows it there; without one, it is added now if only-copied captures are not kept
/// (see [`keep_screenshot`]). Otherwise the entry is still being written and keeps
/// Recap's copy.
pub fn screenshot_saved_later(
    frame: Arc<Frame>,
    entry: Option<EntryId>,
    dest: PathBuf,
    bytes: u64,
) {
    let ctx = context::get();
    match entry {
        Some(entry) => {
            ctx.history.mark_saved(entry, dest, bytes);
        }
        None if !ctx.settings.get().history.keep_copied => {
            let name = file_name(&dest);
            keep_screenshot(frame, Some((dest, bytes)), name, None);
        }
        None => {}
    }
}

/// A finished recording or GIF, saved at `capture`'s path (`bytes` long): to Quick access
/// on `screen`, then History. `frame` is one of its frames, for the thumbnails.
pub fn media_finished(
    capture: Capture,
    bytes: u64,
    frame: Option<Frame>,
    toast: Toast,
    screen: usize,
) {
    let path = capture
        .path()
        .expect("recordings and GIFs are files")
        .to_owned();
    let (kind, size, duration) = (capture.kind(), capture.size(), capture.duration());
    to_quick_access(
        Finished {
            capture,
            name: file_name(&path),
            path: path.clone(),
            bytes: Some(bytes),
            thumb: frame.as_ref().map(|f| Arc::new(f.thumbnail(THUMB_SIZE))),
            toast: Some(toast),
        },
        screen,
    );
    history_jobs::add_media(kind, path, size, bytes, duration.unwrap_or_default(), frame);
}

/// A finished screenshot, saved at `path` (`bytes`) or only copied (then `path` is where
/// Save would put it): to Quick access on `screen`, then History.
pub fn screenshot_finished(
    frame: Arc<Frame>,
    path: PathBuf,
    bytes: Option<u64>,
    toast: Option<Toast>,
    screen: usize,
) {
    let name = file_name(&path);
    let card = to_quick_access(
        Finished {
            capture: Capture::Image {
                path: bytes.map(|_| path.clone()),
                frame: frame.clone(),
            },
            name: name.clone(),
            path: path.clone(),
            bytes,
            thumb: None,
            toast,
        },
        screen,
    );
    keep_screenshot(frame, bytes.map(|b| (path, b)), name, card);
}
