//! Adding captures to History off the GUI thread (it encodes a thumbnail, and Recap's own
//! copy for captures that were only copied). The process waits for these before quitting.

use std::path::PathBuf;
use std::sync::Arc;
use std::time::SystemTime;

use recap_core::Frame;
use recap_core::history::EntryId;

use crate::bridge::native;
use crate::context;

/// Add a screenshot. `saved` is the file the user saved and its size, if any. `then` runs
/// on the worker thread with the new entry's id; queue to the GUI thread from there.
pub fn add_screenshot(
    frame: Arc<Frame>,
    saved: Option<(PathBuf, u64)>,
    name: String,
    then: impl FnOnce(EntryId) + Send + 'static,
) {
    let ctx = context::get().clone();
    native::job_started();
    ctx.runtime.spawn_blocking({
        let ctx = ctx.clone();
        move || {
            let result = ctx.history.add_image(
                &frame,
                saved.as_ref().map(|(p, b)| (p.as_path(), *b)),
                &name,
                SystemTime::now(),
                ctx.history_limit(),
            );
            match result {
                Ok((entry, _pruned)) => then(entry),
                Err(e) => eprintln!("recap: could not add to history: {e}"),
            }
            native::job_finished();
        }
    });
}

/// Add a finished recording (with a frame for its thumbnail).
pub fn add_recording(
    path: PathBuf,
    size: recap_core::PxSize,
    bytes: u64,
    duration: std::time::Duration,
    thumb: Option<Frame>,
) {
    let ctx = context::get().clone();
    native::job_started();
    ctx.runtime.spawn_blocking({
        let ctx = ctx.clone();
        move || {
            ctx.history.add_recording(
                &path,
                size,
                bytes,
                duration,
                thumb.as_ref(),
                SystemTime::now(),
                ctx.history_limit(),
            );
            native::job_finished();
        }
    });
}

/// Add an exported video or GIF (Trimmer, To GIF) to History.
pub fn add_media(
    kind: recap_core::CaptureKind,
    path: PathBuf,
    size: recap_core::PxSize,
    bytes: u64,
    duration: std::time::Duration,
    thumb: Option<Frame>,
) {
    let ctx = context::get().clone();
    native::job_started();
    ctx.runtime.spawn_blocking({
        let ctx = ctx.clone();
        move || {
            ctx.history.add_media(
                kind,
                &path,
                size,
                bytes,
                duration,
                thumb.as_ref(),
                SystemTime::now(),
                ctx.history_limit(),
            );
            native::job_finished();
        }
    });
}
