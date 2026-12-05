//! `TrimmerSession`: one Video trimmer window's state (FEATURES › 06, architecture §05 ›
//! Window sessions): the file and what was probed from it (size, frame rate, audio tracks,
//! filmstrip, waveforms), the trim range, the export options and its running export.
//!
//! Playback itself is Qt Multimedia's `MediaPlayer` in QML; the session owns the range rules
//! and the export. Each window has its own session and its own job, so Trimmers export side
//! by side; closing a window cancels its own export only.

use std::path::PathBuf;
use std::pin::Pin;
use std::sync::atomic::{AtomicU32, Ordering};
use std::time::Duration;

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{QList, QString};
use recap_core::{CaptureKind, PxSize, fsutil, naming};
use recap_media::{ExportJob, ExportSpec, Format, JobState, MediaInfo, Quality, probe};

use crate::bridge::{native, quick_access, windows};
use crate::context;
use crate::trim::{self, TrimRange};

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
        include!("cxx-qt-lib/qlist.h");
        type QList_f64 = cxx_qt_lib::QList<f64>;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        // --- the file
        /// Probed and ready to play.
        #[qproperty(bool, loaded, READ, NOTIFY)]
        /// Why it could not be opened; empty otherwise.
        #[qproperty(QString, error, READ, NOTIFY)]
        #[qproperty(QString, name, READ, NOTIFY)]
        /// `W × H · 30 fps · 0:14.2`.
        #[qproperty(QString, meta, READ, NOTIFY)]
        /// `file://` URL for the player.
        #[qproperty(QString, source, READ, NOTIFY)]
        /// Seconds.
        #[qproperty(f64, duration, READ, NOTIFY)]
        #[qproperty(f64, fps, READ, NOTIFY)]
        #[qproperty(i32, video_width, READ, NOTIFY)]
        #[qproperty(i32, video_height, READ, NOTIFY)]
        #[qproperty(bool, has_system, READ, NOTIFY)]
        #[qproperty(bool, has_mic, READ, NOTIFY)]
        /// Peak per slice, 0–1, for the waveform lanes; empty until read.
        #[qproperty(QList_f64, system_wave, READ, NOTIFY)]
        #[qproperty(QList_f64, mic_wave, READ, NOTIFY)]
        /// `file://` URL of the filmstrip (frames side by side); empty until made.
        #[qproperty(QString, filmstrip, READ, NOTIFY)]
        #[qproperty(i32, filmstrip_frames, READ, NOTIFY)]
        // --- the range (seconds)
        #[qproperty(f64, start, READ, NOTIFY)]
        #[qproperty(f64, end, READ, NOTIFY)]
        // --- export options
        /// `mp4`, `gif` or `webm`.
        #[qproperty(QString, format, READ, WRITE = set_format, NOTIFY)]
        /// `original`, `high` or `small`.
        #[qproperty(QString, quality, READ, WRITE = set_quality, NOTIFY)]
        #[qproperty(i32, gif_fps, READ, WRITE = set_gif_fps, NOTIFY)]
        #[qproperty(i32, gif_width, READ, WRITE = set_gif_width, NOTIFY)]
        #[qproperty(bool, keep_system, READ, WRITE = set_keep_system, NOTIFY)]
        #[qproperty(bool, keep_mic, READ, WRITE = set_keep_mic, NOTIFY)]
        /// `3.4 MB`.
        #[qproperty(QString, estimate, READ, NOTIFY)]
        // --- the export
        /// `idle`, `running`, `done` or `failed`.
        #[qproperty(QString, export_state, READ, NOTIFY)]
        /// 0–1.
        #[qproperty(f64, export_progress, READ, NOTIFY)]
        /// `Frame x / N`.
        #[qproperty(QString, export_frames, READ, NOTIFY)]
        /// The finished file's name, and `3.4 MB · saved to ~/Videos/Recap`.
        #[qproperty(QString, export_file, READ, NOTIFY)]
        #[qproperty(QString, export_info, READ, NOTIFY)]
        type TrimmerSession = super::TrimmerSessionRust;

        fn set_format(self: Pin<&mut TrimmerSession>, v: QString);
        fn set_quality(self: Pin<&mut TrimmerSession>, v: QString);
        fn set_gif_fps(self: Pin<&mut TrimmerSession>, v: i32);
        fn set_gif_width(self: Pin<&mut TrimmerSession>, v: i32);
        fn set_keep_system(self: Pin<&mut TrimmerSession>, v: bool);
        fn set_keep_mic(self: Pin<&mut TrimmerSession>, v: bool);

        /// Take the file of `Windows` request `id` (once, when the window is created).
        #[qinvokable]
        fn load_request(self: Pin<&mut TrimmerSession>, id: i32) -> bool;

        /// Drag a handle, type a value: clamped, returns where it landed.
        #[qinvokable]
        fn set_start(self: Pin<&mut TrimmerSession>, t: f64) -> f64;
        #[qinvokable]
        fn set_end(self: Pin<&mut TrimmerSession>, t: f64) -> f64;
        /// Drag inside the range: move it to start at `t`.
        #[qinvokable]
        fn move_range(self: Pin<&mut TrimmerSession>, t: f64);
        /// `I` / `O`: set the point at the playhead and say so.
        #[qinvokable]
        fn start_here(self: Pin<&mut TrimmerSession>, t: f64);
        #[qinvokable]
        fn end_here(self: Pin<&mut TrimmerSession>, t: f64);
        /// A typed Start / End: false (and nothing changes) when it is not a time.
        #[qinvokable]
        fn type_start(self: Pin<&mut TrimmerSession>, text: &QString) -> bool;
        #[qinvokable]
        fn type_end(self: Pin<&mut TrimmerSession>, text: &QString) -> bool;
        /// Where Play starts from playhead `t`.
        #[qinvokable]
        fn play_from(self: &TrimmerSession, t: f64) -> f64;
        /// `m:ss.s`.
        #[qinvokable]
        fn time(self: &TrimmerSession, t: f64) -> QString;
        /// `(−2.8s)`.
        #[qinvokable]
        fn cut_label(self: &TrimmerSession) -> QString;

        #[qinvokable]
        fn start_export(self: Pin<&mut TrimmerSession>);
        #[qinvokable]
        fn cancel_export(self: Pin<&mut TrimmerSession>);
        /// Check the running export (QML calls this every 100 ms while it runs).
        #[qinvokable]
        fn poll_export(self: Pin<&mut TrimmerSession>);
        /// Close the finished/failed dialog.
        #[qinvokable]
        fn dismiss_export(self: Pin<&mut TrimmerSession>);
        #[qinvokable]
        fn show_in_folder(self: Pin<&mut TrimmerSession>);
        #[qinvokable]
        fn copy_file(self: Pin<&mut TrimmerSession>);
        /// Settings (gear): not built yet.
        #[qinvokable]
        fn open_settings(self: Pin<&mut TrimmerSession>);

        #[qsignal]
        fn toast(self: Pin<&mut TrimmerSession>, text: QString, icon: QString, tone: QString);
    }

    impl cxx_qt::Threading for TrimmerSession {}
}

/// Frames in the filmstrip, and their height (2× the 58 px lane).
const FILMSTRIP_FRAMES: u32 = 40;
const FILMSTRIP_HEIGHT: u32 = 116;
/// Slices per waveform.
const WAVE_BUCKETS: usize = 600;

static NEXT_SESSION: AtomicU32 = AtomicU32::new(1);

pub struct TrimmerSessionRust {
    loaded: bool,
    error: QString,
    name: QString,
    meta: QString,
    source: QString,
    duration: f64,
    fps: f64,
    video_width: i32,
    video_height: i32,
    has_system: bool,
    has_mic: bool,
    system_wave: QList<f64>,
    mic_wave: QList<f64>,
    filmstrip: QString,
    filmstrip_frames: i32,
    start: f64,
    end: f64,
    format: QString,
    quality: QString,
    gif_fps: i32,
    gif_width: i32,
    keep_system: bool,
    keep_mic: bool,
    estimate: QString,
    export_state: QString,
    export_progress: f64,
    export_frames: QString,
    export_file: QString,
    export_info: QString,

    id: u32,
    path: PathBuf,
    info: Option<MediaInfo>,
    range: TrimRange,
    job: Option<ExportJob>,
    /// The last finished export.
    output: Option<PathBuf>,
}

impl Default for TrimmerSessionRust {
    fn default() -> Self {
        Self {
            loaded: false,
            error: QString::default(),
            name: QString::default(),
            meta: QString::default(),
            source: QString::default(),
            duration: 0.0,
            fps: 30.0,
            video_width: 0,
            video_height: 0,
            has_system: false,
            has_mic: false,
            system_wave: QList::default(),
            mic_wave: QList::default(),
            filmstrip: QString::default(),
            filmstrip_frames: 0,
            start: 0.0,
            end: 0.0,
            format: QString::from("mp4"),
            quality: QString::from("original"),
            gif_fps: 15,
            gif_width: 640,
            keep_system: true,
            keep_mic: true,
            estimate: QString::default(),
            export_state: QString::from("idle"),
            export_progress: 0.0,
            export_frames: QString::default(),
            export_file: QString::default(),
            export_info: QString::default(),
            id: NEXT_SESSION.fetch_add(1, Ordering::Relaxed),
            path: PathBuf::new(),
            info: None,
            range: TrimRange::new(0.0),
            job: None,
            output: None,
        }
    }
}

impl Drop for TrimmerSessionRust {
    fn drop(&mut self) {
        // The job cancels itself (and deletes its partial file) when dropped.
        if self.job.take().is_some() {
            native::job_finished();
        }
        let _ = std::fs::remove_file(filmstrip_path(self.id));
    }
}

fn qs(s: &str) -> QString {
    QString::from(s)
}

fn filmstrip_path(id: u32) -> PathBuf {
    quick_access::session_dir().join(format!("trim-{id}.png"))
}

fn qlist(v: &[f32]) -> QList<f64> {
    let mut l = QList::default();
    l.reserve(v.len() as isize);
    for x in v {
        l.append(*x as f64);
    }
    l
}

impl qobject::TrimmerSession {
    fn load_request(mut self: Pin<&mut Self>, id: i32) -> bool {
        let Some(windows::OpenRequest::Trimmer(input)) = windows::take(id) else {
            return false;
        };
        let name = input
            .path
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_default();
        self.as_mut().set_name(qs(&name));
        self.as_mut()
            .set_source(qs(&quick_access::file_url(&input.path)));
        self.as_mut().rust_mut().path = input.path.clone();
        let gif = context::get().settings.get().quick_access.gif.clone();
        self.as_mut().set_gif_fps(gif.fps as i32);
        self.as_mut()
            .set_gif_width(gif.width.pixels().map_or(960, |w| w as i32));

        let thread = self.qt_thread();
        let path = input.path;
        let session = self.id;
        native::job_started();
        context::get().runtime.spawn_blocking(move || {
            let info = probe::probe(&path);
            let info2 = info.as_ref().ok().cloned();
            let _ = thread.queue(move |s| s.probed(info.map_err(|e| e.to_string())));
            native::job_finished();
            let Some(info) = info2 else { return };
            // Filmstrip and waveforms, for the timeline.
            let ar = info.size.width as f64 / info.size.height.max(1) as f64;
            let frame = PxSize::new(
                ((FILMSTRIP_HEIGHT as f64 * ar).round() as u32).max(2),
                FILMSTRIP_HEIGHT,
            );
            let strip = probe::filmstrip(&path, &info, FILMSTRIP_FRAMES, frame)
                .map_err(|e| e.to_string())
                .and_then(|f| f.to_png().map_err(|e| e.to_string()))
                .and_then(|png| {
                    let p = filmstrip_path(session);
                    fsutil::write_atomic(&p, &png).map_err(|e| e.to_string())?;
                    Ok(p)
                });
            match strip {
                Ok(p) => {
                    let _ = thread.queue(move |mut s| {
                        s.as_mut().set_filmstrip_frames(FILMSTRIP_FRAMES as i32);
                        s.as_mut().set_filmstrip(qs(&quick_access::file_url(&p)));
                    });
                }
                Err(e) => eprintln!("recap: no filmstrip for {}: {e}", path.display()),
            }
            for track in &info.audio {
                let wave = probe::waveform(&path, track.index, WAVE_BUCKETS).unwrap_or_default();
                let mic = track.is_mic();
                let _ = thread.queue(move |mut s| {
                    if mic {
                        s.as_mut().set_mic_wave(qlist(&wave));
                    } else {
                        s.as_mut().set_system_wave(qlist(&wave));
                    }
                });
            }
        });
        true
    }

    fn probed(mut self: Pin<&mut Self>, info: Result<MediaInfo, String>) {
        let info = match info {
            Ok(i) => i,
            Err(e) => {
                eprintln!("recap: {e}");
                self.as_mut().set_error(qs("Could not open this video"));
                return;
            }
        };
        let secs = info.duration.as_secs_f64();
        let has_mic = info.audio.iter().any(|a| a.is_mic());
        let has_system = info.audio.iter().any(|a| !a.is_mic());
        self.as_mut().set_meta(qs(&format!(
            "{} × {} · {} fps · {}",
            info.size.width,
            info.size.height,
            (info.fps * 100.0).round() / 100.0,
            trim::format_time(secs)
        )));
        self.as_mut().set_duration(secs);
        self.as_mut().set_fps(info.fps);
        self.as_mut().set_video_width(info.size.width as i32);
        self.as_mut().set_video_height(info.size.height as i32);
        self.as_mut().set_has_system(has_system);
        self.as_mut().set_has_mic(has_mic);
        {
            let mut r = self.as_mut().rust_mut();
            r.range = TrimRange::new(secs);
            r.info = Some(info);
        }
        self.as_mut().range_changed();
        self.as_mut().set_loaded(true);
    }

    /// Push the range out, and the estimate that follows it.
    fn range_changed(mut self: Pin<&mut Self>) {
        let r = self.range;
        if self.start != r.start {
            self.as_mut().rust_mut().start = r.start;
            self.as_mut().start_changed();
        }
        if self.end != r.end {
            self.as_mut().rust_mut().end = r.end;
            self.as_mut().end_changed();
        }
        self.update_estimate();
    }

    fn spec(&self) -> Option<ExportSpec> {
        let info = self.info.as_ref()?;
        let format = Format::from_id(&self.format.to_string()).unwrap_or(Format::Mp4);
        let audio = info
            .audio
            .iter()
            .filter(|a| {
                if a.is_mic() {
                    self.keep_mic
                } else {
                    self.keep_system
                }
            })
            .map(|a| a.index)
            .collect();
        Some(ExportSpec {
            input: self.path.clone(),
            output: PathBuf::new(),
            start: Duration::from_secs_f64(self.range.start),
            end: Duration::from_secs_f64(self.range.end),
            format,
            quality: Quality::from_id(&self.quality.to_string()).unwrap_or(Quality::Original),
            gif_fps: self.gif_fps.max(1) as u32,
            gif_width: Some((self.gif_width.max(2) as u32).min(info.size.width)),
            gif_loop: context::get().settings.get().quick_access.gif.loop_forever,
            audio,
            source_fps: info.fps,
        })
    }

    fn update_estimate(mut self: Pin<&mut Self>) {
        let text = self.spec().map_or_else(String::new, |s| {
            recap_core::capture::format_bytes(recap_media::export::estimate_bytes(
                &s,
                self.has_system,
                self.has_mic,
            ))
        });
        self.as_mut().set_estimate(qs(&text));
    }

    fn set_format(mut self: Pin<&mut Self>, v: QString) {
        if Format::from_id(&v.to_string()).is_some() && self.format != v {
            self.as_mut().rust_mut().format = v;
            self.as_mut().format_changed();
            self.update_estimate();
        }
    }

    fn set_quality(mut self: Pin<&mut Self>, v: QString) {
        if Quality::from_id(&v.to_string()).is_some() && self.quality != v {
            self.as_mut().rust_mut().quality = v;
            self.as_mut().quality_changed();
            self.update_estimate();
        }
    }

    fn set_gif_fps(mut self: Pin<&mut Self>, v: i32) {
        if self.gif_fps != v {
            self.as_mut().rust_mut().gif_fps = v.clamp(1, 60);
            self.as_mut().gif_fps_changed();
            self.update_estimate();
        }
    }

    fn set_gif_width(mut self: Pin<&mut Self>, v: i32) {
        if self.gif_width != v {
            self.as_mut().rust_mut().gif_width = v.max(2);
            self.as_mut().gif_width_changed();
            self.update_estimate();
        }
    }

    fn set_keep_system(mut self: Pin<&mut Self>, v: bool) {
        if self.keep_system != v {
            self.as_mut().rust_mut().keep_system = v;
            self.as_mut().keep_system_changed();
            self.update_estimate();
        }
    }

    fn set_keep_mic(mut self: Pin<&mut Self>, v: bool) {
        if self.keep_mic != v {
            self.as_mut().rust_mut().keep_mic = v;
            self.as_mut().keep_mic_changed();
            self.update_estimate();
        }
    }

    fn set_start(mut self: Pin<&mut Self>, t: f64) -> f64 {
        let v = self.as_mut().rust_mut().range.set_start(t);
        self.range_changed();
        v
    }

    fn set_end(mut self: Pin<&mut Self>, t: f64) -> f64 {
        let v = self.as_mut().rust_mut().range.set_end(t);
        self.range_changed();
        v
    }

    fn move_range(mut self: Pin<&mut Self>, t: f64) {
        self.as_mut().rust_mut().range.move_to(t);
        self.range_changed();
    }

    fn start_here(mut self: Pin<&mut Self>, t: f64) {
        let v = self.as_mut().set_start(t);
        let msg = format!("Start set to {}", trim::format_time(v));
        self.toast(qs(&msg), qs("bracketL"), qs("ok"));
    }

    fn end_here(mut self: Pin<&mut Self>, t: f64) {
        let v = self.as_mut().set_end(t);
        let msg = format!("End set to {}", trim::format_time(v));
        self.toast(qs(&msg), qs("bracketR"), qs("ok"));
    }

    fn type_start(self: Pin<&mut Self>, text: &QString) -> bool {
        match trim::parse_time(&text.to_string()) {
            Some(t) => {
                self.set_start(t);
                true
            }
            None => false,
        }
    }

    fn type_end(self: Pin<&mut Self>, text: &QString) -> bool {
        match trim::parse_time(&text.to_string()) {
            Some(t) => {
                self.set_end(t);
                true
            }
            None => false,
        }
    }

    fn play_from(&self, t: f64) -> f64 {
        self.range.play_from(t, self.fps)
    }

    fn time(&self, t: f64) -> QString {
        qs(&trim::format_time(t))
    }

    fn cut_label(&self) -> QString {
        qs(&trim::cut_label(&self.range))
    }

    fn start_export(mut self: Pin<&mut Self>) {
        if self.job.is_some() {
            return;
        }
        let Some(mut spec) = self.spec() else {
            return;
        };
        let dir = context::get().settings.get().files.recordings_path();
        spec.output = trim::output_path(&dir, &self.path, spec.format.id());
        native::job_started();
        let job = ExportJob::start(spec);
        let (_, total) = job.progress();
        self.as_mut().rust_mut().job = Some(job);
        self.as_mut().set_export_progress(0.0);
        self.as_mut()
            .set_export_frames(qs(&format!("Frame 0 / {total}")));
        self.as_mut().set_export_state(qs("running"));
    }

    fn cancel_export(mut self: Pin<&mut Self>) {
        if let Some(j) = &self.job {
            j.cancel();
        }
        self.as_mut().poll_export();
    }

    fn poll_export(mut self: Pin<&mut Self>) {
        let Some(job) = &self.job else {
            return;
        };
        let (done, total) = job.progress();
        let state = job.state();
        let output = job.spec.output.clone();
        let kind = if job.spec.format == Format::Gif {
            CaptureKind::Gif
        } else {
            CaptureKind::Recording
        };
        let ext = job.spec.format.id().to_uppercase();
        self.as_mut()
            .set_export_progress(done as f64 / total.max(1) as f64);
        self.as_mut()
            .set_export_frames(qs(&format!("Frame {done} / {total}")));
        if state == JobState::Running {
            return;
        }
        self.as_mut().rust_mut().job = None;
        native::job_finished();
        match state {
            JobState::Done { bytes } => {
                let name = output
                    .file_name()
                    .map(|n| n.to_string_lossy().into_owned())
                    .unwrap_or_default();
                let dir = output
                    .parent()
                    .map(naming::contract_tilde)
                    .unwrap_or_default();
                println!("Exported {ext} to {}", naming::contract_tilde(&output));
                self.as_mut().set_export_progress(1.0);
                self.as_mut().set_export_file(qs(&name));
                self.as_mut().set_export_info(qs(&format!(
                    "{} · saved to {dir}",
                    recap_core::capture::format_bytes(bytes)
                )));
                self.as_mut().rust_mut().output = Some(output.clone());
                self.as_mut().set_export_state(qs("done"));
                let msg = format!("Exported {name}");
                crate::media_jobs::publish(output, kind, msg);
            }
            JobState::Cancelled => {
                self.as_mut().set_export_state(qs("idle"));
                self.as_mut()
                    .toast(qs("Export cancelled"), qs("x"), qs("info"));
            }
            JobState::Failed(e) => {
                eprintln!("recap: export failed: {e}");
                self.as_mut().set_export_info(qs(&e));
                self.as_mut().set_export_state(qs("failed"));
            }
            JobState::Running => {}
        }
    }

    fn dismiss_export(mut self: Pin<&mut Self>) {
        if self.job.is_none() {
            self.as_mut().set_export_state(qs("idle"));
        }
    }

    fn show_in_folder(mut self: Pin<&mut Self>) {
        if let Some(p) = self.output.clone() {
            crate::bridge::history::show_in_folder(&p);
            let msg = format!(
                "Opened {}",
                p.parent().map(naming::contract_tilde).unwrap_or_default()
            );
            self.as_mut().toast(qs(&msg), qs("folder"), qs("ok"));
        }
    }

    fn copy_file(mut self: Pin<&mut Self>) {
        if let Some(p) = self.output.clone() {
            native::set_clipboard_url(&qs(&quick_access::file_url(&p)));
            native::hold_clipboard();
            self.as_mut()
                .toast(qs("Copied file to clipboard"), qs("copy"), qs("ok"));
        }
    }

    /// The gear button and Ctrl+, open Settings at the section for this window.
    fn open_settings(self: Pin<&mut Self>) {
        crate::bridge::windows::open_settings("files");
    }
}

/// Setters for the read-only properties: set and notify when the value changes.
macro_rules! setters {
    ($($name:ident: $field:ident: $t:ty => $notify:ident;)*) => {
        impl qobject::TrimmerSession {
            $(fn $name(mut self: Pin<&mut Self>, v: $t) {
                if self.$field != v {
                    self.as_mut().rust_mut().$field = v;
                    self.as_mut().$notify();
                }
            })*
        }
    };
}

setters! {
    set_loaded: loaded: bool => loaded_changed;
    set_error: error: QString => error_changed;
    set_name: name: QString => name_changed;
    set_meta: meta: QString => meta_changed;
    set_source: source: QString => source_changed;
    set_duration: duration: f64 => duration_changed;
    set_fps: fps: f64 => fps_changed;
    set_video_width: video_width: i32 => video_width_changed;
    set_video_height: video_height: i32 => video_height_changed;
    set_has_system: has_system: bool => has_system_changed;
    set_has_mic: has_mic: bool => has_mic_changed;
    set_system_wave: system_wave: QList<f64> => system_wave_changed;
    set_mic_wave: mic_wave: QList<f64> => mic_wave_changed;
    set_filmstrip: filmstrip: QString => filmstrip_changed;
    set_filmstrip_frames: filmstrip_frames: i32 => filmstrip_frames_changed;
    set_estimate: estimate: QString => estimate_changed;
    set_export_state: export_state: QString => export_state_changed;
    set_export_progress: export_progress: f64 => export_progress_changed;
    set_export_frames: export_frames: QString => export_frames_changed;
    set_export_file: export_file: QString => export_file_changed;
    set_export_info: export_info: QString => export_info_changed;
}
