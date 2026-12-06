//! Finished exports (Trimmer, To GIF) go to Quick access and History like any capture
//! (architecture §06 › Where captures go).

use std::path::PathBuf;

use recap_core::capture::AudioTracks;
use recap_core::{Capture, CaptureKind, Frame, PxSize};
use recap_media::probe;

use crate::bridge::{native, windows};
use crate::captures::{self, Toast};
use crate::{context, controller};

/// A frame of `path` for its card and History thumbnail. Blocking.
pub fn thumbnail(path: &std::path::Path, info: &recap_media::MediaInfo) -> Option<Frame> {
    if info.size.is_empty() {
        return None;
    }
    let fit = info.size.fit_within(recap_core::quick_access::THUMB_SIZE);
    let size = PxSize::new(fit.width.max(2), fit.height.max(2));
    probe::filmstrip(path, info, 1, size).ok()
}

/// Add the file at `path` (an export that just finished: a recording or a GIF) to Quick
/// access and History, and show `toast` there. Any thread: the probe and thumbnail run on a
/// worker.
pub fn publish(path: PathBuf, kind: CaptureKind, toast: String) {
    assert_ne!(
        kind,
        CaptureKind::Screenshot,
        "exports are recordings or GIFs"
    );
    native::job_started();
    context::get().runtime.spawn_blocking(move || {
        let info = match probe::probe(&path) {
            Ok(i) => i,
            Err(e) => {
                eprintln!("recap: could not read the export {}: {e}", path.display());
                native::job_finished();
                return;
            }
        };
        let thumb = thumbnail(&path, &info);
        windows::on_gui_thread(move || {
            let (capture, icon) = match kind {
                CaptureKind::Gif => (
                    Capture::Gif {
                        path: path.clone(),
                        size: info.size,
                        duration: info.duration,
                        fps: info.fps.round() as u32,
                    },
                    "gif",
                ),
                CaptureKind::Recording | CaptureKind::Screenshot => (
                    Capture::Video {
                        path: path.clone(),
                        size: info.size,
                        duration: info.duration,
                        audio: AudioTracks {
                            system: info.audio.iter().any(|a| !a.is_mic()),
                            mic: info.audio.iter().any(|a| a.is_mic()),
                        },
                    },
                    "save",
                ),
            };
            let screen = controller::with(|c| c.quick_screen());
            captures::media_finished(capture, info.bytes, thumb, Toast::ok(toast, icon), screen);
            native::job_finished();
        });
    });
}
