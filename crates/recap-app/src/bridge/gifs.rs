//! `Gifs` QML singleton: Convert to GIF from a Quick access or History card (FEATURES › 05 ›
//! Convert to GIF popover, 08 › To GIF). One job per source file; both card lists show its
//! progress. The finished GIF goes to Quick access and History like any capture.
//!
//! Cards name their source by `file://` URL. QML polls ([`poll`](qobject::Gifs::poll)) while
//! jobs run and re-reads the progress when `generation` changes.

use std::collections::HashMap;
use std::path::{Path, PathBuf};
use std::pin::Pin;
use std::time::Duration;

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{QString, QUrl};
use recap_core::CaptureKind;
use recap_media::{ExportJob, ExportSpec, Format, JobState, MediaInfo, Quality, probe};

use crate::bridge::native;
use crate::{context, trim};

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[qml_singleton]
        /// Conversions running.
        #[qproperty(i32, jobs, READ, NOTIFY)]
        /// Changes whenever progress or a probed size does: bind to it to re-read.
        #[qproperty(i32, generation, READ, NOTIFY)]
        /// Settings › Quick access › GIF defaults.
        #[qproperty(i32, default_fps, READ, NOTIFY)]
        /// `480`, `640` or `full`.
        #[qproperty(QString, default_width, READ, NOTIFY)]
        #[qproperty(bool, default_loop, READ, NOTIFY)]
        /// Settings › Quick access › Play recordings on hover.
        #[qproperty(bool, play_on_hover, READ, NOTIFY)]
        type Gifs = super::GifsRust;

        /// The popover opened for `url`: learn its size and length for the estimate, and
        /// read the defaults again.
        #[qinvokable]
        fn prepare(self: Pin<&mut Gifs>, url: &QString);
        /// `≈ 2.1 MB · 150 frames`, or empty until the file is probed.
        #[qinvokable]
        fn estimate(self: &Gifs, url: &QString, fps: i32, width: &QString) -> QString;
        /// Start converting; false if one already runs for this file.
        #[qinvokable]
        fn convert(
            self: Pin<&mut Gifs>,
            url: &QString,
            fps: i32,
            width: &QString,
            loop_forever: bool,
        ) -> bool;
        #[qinvokable]
        fn cancel(self: Pin<&mut Gifs>, url: &QString);
        #[qinvokable]
        fn busy(self: &Gifs, url: &QString) -> bool;
        /// 0–1.
        #[qinvokable]
        fn progress(self: &Gifs, url: &QString) -> f64;
        /// `Frame x / N · 15 fps · 640px`.
        #[qinvokable]
        fn progress_text(self: &Gifs, url: &QString) -> QString;
        /// Check the running jobs (QML calls this every 100 ms while `jobs > 0`).
        #[qinvokable]
        fn poll(self: Pin<&mut Gifs>);

        #[qsignal]
        fn toast(self: Pin<&mut Gifs>, text: QString, icon: QString, tone: QString);
    }

    impl cxx_qt::Threading for Gifs {}
    impl cxx_qt::Initialize for Gifs {}
}

struct Job {
    job: ExportJob,
    label: String,
}

pub struct GifsRust {
    jobs: i32,
    generation: i32,
    default_fps: i32,
    default_width: QString,
    default_loop: bool,
    play_on_hover: bool,
    running: HashMap<PathBuf, Job>,
    info: HashMap<PathBuf, MediaInfo>,
    probing: std::collections::HashSet<PathBuf>,
}

impl Default for GifsRust {
    fn default() -> Self {
        Self {
            jobs: 0,
            generation: 0,
            default_fps: 15,
            default_width: QString::from("640"),
            default_loop: true,
            play_on_hover: true,
            running: HashMap::new(),
            info: HashMap::new(),
            probing: Default::default(),
        }
    }
}

fn path_of(url: &QString) -> PathBuf {
    match QUrl::from(url).to_local_file() {
        Some(p) if !p.is_empty() => PathBuf::from(p.to_string()),
        _ => PathBuf::from(url.to_string()),
    }
}

/// `480`/`640` → pixels, `full` → none.
fn width_px(width: &QString) -> Option<u32> {
    width.to_string().parse().ok()
}

fn spec(
    source: &Path,
    info: Option<&MediaInfo>,
    fps: i32,
    width: Option<u32>,
    loop_forever: bool,
) -> ExportSpec {
    let duration = info.map_or(Duration::ZERO, |i| i.duration);
    ExportSpec {
        input: source.to_owned(),
        output: PathBuf::new(),
        start: Duration::ZERO,
        end: duration,
        format: Format::Gif,
        quality: Quality::Original,
        gif_fps: fps.clamp(1, 60) as u32,
        gif_width: width.map(|w| info.map_or(w, |i| w.min(i.size.width))),
        gif_loop: loop_forever,
        audio: Vec::new(),
        source_fps: info.map_or(30.0, |i| i.fps),
    }
}

impl cxx_qt::Initialize for qobject::Gifs {
    fn initialize(self: Pin<&mut Self>) {
        self.read_settings();
    }
}

impl qobject::Gifs {
    fn read_settings(mut self: Pin<&mut Self>) {
        let s = context::get().settings.get();
        let g = &s.quick_access.gif;
        let width = QString::from(
            g.width
                .pixels()
                .map_or("full".to_owned(), |w| w.to_string())
                .as_str(),
        );
        let mut r = self.as_mut().rust_mut();
        let changed = r.default_fps != g.fps as i32
            || r.default_width != width
            || r.default_loop != g.loop_forever
            || r.play_on_hover != s.quick_access.play_on_hover;
        r.default_fps = g.fps as i32;
        r.default_width = width;
        r.default_loop = g.loop_forever;
        r.play_on_hover = s.quick_access.play_on_hover;
        if changed {
            self.as_mut().default_fps_changed();
            self.as_mut().default_width_changed();
            self.as_mut().default_loop_changed();
            self.as_mut().play_on_hover_changed();
        }
    }

    fn bump(mut self: Pin<&mut Self>) {
        let g = self.generation.wrapping_add(1);
        self.as_mut().rust_mut().generation = g;
        self.as_mut().generation_changed();
    }

    fn prepare(mut self: Pin<&mut Self>, url: &QString) {
        self.as_mut().read_settings();
        let path = path_of(url);
        if self.info.contains_key(&path) || !self.as_mut().rust_mut().probing.insert(path.clone()) {
            return;
        }
        let thread = self.qt_thread();
        context::get().runtime.spawn_blocking(move || {
            let info = probe::probe(&path);
            let _ = thread.queue(move |mut g| {
                g.as_mut().rust_mut().probing.remove(&path);
                match info {
                    Ok(i) => {
                        g.as_mut().rust_mut().info.insert(path, i);
                        g.bump();
                    }
                    Err(e) => eprintln!("recap: {e}"),
                }
            });
        });
    }

    fn estimate(&self, url: &QString, fps: i32, width: &QString) -> QString {
        let path = path_of(url);
        let Some(info) = self.info.get(&path) else {
            return QString::default();
        };
        let s = spec(&path, Some(info), fps, width_px(width), true);
        // "Full" estimates at the video's width.
        let s = ExportSpec {
            gif_width: Some(s.gif_width.unwrap_or(info.size.width)),
            ..s
        };
        let bytes = recap_media::export::estimate_bytes(&s, false, false);
        QString::from(
            format!(
                "≈ {} · {} frames",
                recap_core::capture::format_bytes(bytes),
                s.frames()
            )
            .as_str(),
        )
    }

    fn convert(
        mut self: Pin<&mut Self>,
        url: &QString,
        fps: i32,
        width: &QString,
        loop_forever: bool,
    ) -> bool {
        let source = path_of(url);
        if self.running.contains_key(&source) {
            return false;
        }
        let info = match self
            .info
            .get(&source)
            .cloned()
            .map_or_else(|| probe::probe(&source), Ok)
        {
            Ok(i) => i,
            Err(e) => {
                eprintln!("recap: {e}");
                self.as_mut().toast(
                    QString::from("Could not read the recording"),
                    QString::from("warn"),
                    QString::from("error"),
                );
                return false;
            }
        };
        let dir = context::get().settings.get().files.recordings_path();
        let mut s = spec(&source, Some(&info), fps, width_px(width), loop_forever);
        s.output = trim::gif_path(&dir, &source);
        let w = s.gif_size(info.size).width;
        let label = format!("{} fps · {w}px", s.gif_fps);
        native::job_started();
        let job = ExportJob::start(s);
        {
            let mut r = self.as_mut().rust_mut();
            r.info.insert(source.clone(), info);
            r.running.insert(source, Job { job, label });
        }
        self.as_mut().set_jobs();
        self.bump();
        true
    }

    fn set_jobs(mut self: Pin<&mut Self>) {
        let n = self.running.len() as i32;
        if self.jobs != n {
            self.as_mut().rust_mut().jobs = n;
            self.as_mut().jobs_changed();
        }
    }

    fn cancel(self: Pin<&mut Self>, url: &QString) {
        if let Some(j) = self.running.get(&path_of(url)) {
            j.job.cancel();
        }
        self.poll();
    }

    fn busy(&self, url: &QString) -> bool {
        self.running.contains_key(&path_of(url))
    }

    fn progress(&self, url: &QString) -> f64 {
        self.running.get(&path_of(url)).map_or(0.0, |j| {
            let (done, total) = j.job.progress();
            done as f64 / total.max(1) as f64
        })
    }

    fn progress_text(&self, url: &QString) -> QString {
        self.running
            .get(&path_of(url))
            .map_or_else(QString::default, |j| {
                let (done, total) = j.job.progress();
                QString::from(format!("Frame {done} / {total} · {}", j.label).as_str())
            })
    }

    fn poll(mut self: Pin<&mut Self>) {
        let finished: Vec<(PathBuf, JobState, PathBuf)> = self
            .running
            .iter()
            .filter_map(|(src, j)| match j.job.state() {
                JobState::Running => None,
                s => Some((src.clone(), s, j.job.spec.output.clone())),
            })
            .collect();
        for (src, state, output) in finished {
            self.as_mut().rust_mut().running.remove(&src);
            native::job_finished();
            match state {
                JobState::Done { bytes } => {
                    let msg = format!("GIF ready · {}", recap_core::capture::format_bytes(bytes));
                    println!("{msg}: {}", recap_core::naming::contract_tilde(&output));
                    crate::media_jobs::publish(output, CaptureKind::Gif, msg);
                }
                JobState::Cancelled => self.as_mut().toast(
                    QString::from("Conversion cancelled"),
                    QString::from("x"),
                    QString::from("info"),
                ),
                JobState::Failed(e) => {
                    eprintln!("recap: GIF conversion failed: {e}");
                    self.as_mut().toast(
                        QString::from("Could not convert to GIF"),
                        QString::from("warn"),
                        QString::from("error"),
                    );
                }
                JobState::Running => {}
            }
        }
        self.as_mut().set_jobs();
        self.bump();
    }
}
