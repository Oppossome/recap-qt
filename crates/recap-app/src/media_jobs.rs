//! Finished exports (Trimmer, To GIF) go to Quick access and History like any capture
//! (architecture §06 › Where captures go).

use std::path::PathBuf;
use std::sync::Arc;

use recap_core::capture::AudioTracks;
use recap_core::{Capture, CaptureKind, Frame, PxSize};
use recap_media::probe;

use crate::bridge::{native, windows};
use crate::{context, controller};

/// A frame of `path` for its card and History thumbnail. Blocking.
pub fn thumbnail(path: &std::path::Path, info: &recap_media::MediaInfo) -> Option<Frame> {
    let max = recap_core::quick_access::THUMB_SIZE;
    let s = info.size;
    if s.is_empty() {
        return None;
    }
    let scale = (max.width as f64 / s.width as f64)
        .min(max.height as f64 / s.height as f64)
        .min(1.0);
    let size = PxSize::new(
        ((s.width as f64 * scale) as u32).max(2),
        ((s.height as f64 * scale) as u32).max(2),
    );
    probe::filmstrip(path, info, 1, size).ok()
}

/// Add the file at `path` (an export that just finished) to Quick access and History, and
/// show `toast` there. Any thread: the probe and thumbnail run on a worker.
pub fn publish(path: PathBuf, kind: CaptureKind, toast: String) {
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
            let name = path
                .file_name()
                .map(|n| n.to_string_lossy().into_owned())
                .unwrap_or_default();
            let capture = match kind {
                CaptureKind::Gif => Capture::Gif {
                    path: path.clone(),
                    size: info.size,
                    duration: info.duration,
                    fps: info.fps.round() as u32,
                },
                _ => Capture::Video {
                    path: path.clone(),
                    size: info.size,
                    duration: info.duration,
                    audio: AudioTracks {
                        system: info.audio.iter().any(|a| !a.is_mic()),
                        mic: info.audio.iter().any(|a| a.is_mic()),
                    },
                },
            };
            if context::get()
                .settings
                .get()
                .quick_access
                .show_after_capture
            {
                controller::with(|c| {
                    let screen = c.quick_screen();
                    let (id, pushed_out) = c.add_capture(capture, name, path.clone(), screen);
                    crate::bridge::quick_access::discard_files(&pushed_out);
                    c.quick_mut(|q| {
                        q.mark_saved(id, path.clone(), info.bytes);
                        if let (Some(card), Some(t)) = (q.get_mut(id), &thumb) {
                            card.thumb = Some(Arc::new(t.clone()));
                        }
                    });
                    c.push_quick_toast(
                        toast,
                        if kind == CaptureKind::Gif {
                            "gif"
                        } else {
                            "save"
                        },
                    );
                });
                native::set_cards_shown(true);
            }
            crate::history_jobs::add_media(kind, path, info.size, info.bytes, info.duration, thumb);
            windows::capture_finished();
            native::job_finished();
        });
    });
}
