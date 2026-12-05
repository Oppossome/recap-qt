//! Exports (FEATURES › 06 › Export as, 05 › Convert to GIF): a range of a video to MP4,
//! WebM or GIF, run by FFmpeg as a background job with progress and cancel. Each job is its
//! own process, so several can run at once (two Trimmers, a GIF from a card).
//!
//! The estimates are the ones the mockups show (rough bytes per second for each format).

use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use recap_core::PxSize;

use crate::probe::ffmpeg;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Format {
    Mp4,
    Webm,
    Gif,
}

impl Format {
    pub fn id(self) -> &'static str {
        match self {
            Format::Mp4 => "mp4",
            Format::Webm => "webm",
            Format::Gif => "gif",
        }
    }

    pub fn from_id(id: &str) -> Option<Format> {
        [Format::Mp4, Format::Webm, Format::Gif]
            .into_iter()
            .find(|f| f.id() == id)
    }
}

/// MP4 / WebM quality.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Quality {
    Original,
    High,
    Small,
}

impl Quality {
    pub fn id(self) -> &'static str {
        match self {
            Quality::Original => "original",
            Quality::High => "high",
            Quality::Small => "small",
        }
    }

    pub fn from_id(id: &str) -> Option<Quality> {
        [Quality::Original, Quality::High, Quality::Small]
            .into_iter()
            .find(|q| q.id() == id)
    }

    /// Relative bitrate in the estimates.
    fn factor(self) -> f64 {
        match self {
            Quality::Original => 1.0,
            Quality::High => 0.6,
            Quality::Small => 0.3,
        }
    }
}

#[derive(Debug, Clone, PartialEq)]
pub struct ExportSpec {
    pub input: PathBuf,
    pub output: PathBuf,
    /// The range to keep.
    pub start: Duration,
    pub end: Duration,
    pub format: Format,
    pub quality: Quality,
    /// GIF frame rate and width (`None`: the video's own width).
    pub gif_fps: u32,
    pub gif_width: Option<u32>,
    pub gif_loop: bool,
    /// Audio tracks to keep (`0:a:N`), MP4 / WebM only.
    pub audio: Vec<usize>,
    /// Frame rate of the input (progress counts frames).
    pub source_fps: f64,
}

impl ExportSpec {
    pub fn length(&self) -> Duration {
        self.end.saturating_sub(self.start)
    }

    /// Frames the export will have.
    pub fn frames(&self) -> u64 {
        let fps = match self.format {
            Format::Gif => self.gif_fps as f64,
            _ => self.source_fps,
        };
        (self.length().as_secs_f64() * fps).round().max(1.0) as u64
    }

    /// GIF size for a video of `size`, keeping the aspect ratio, even height.
    pub fn gif_size(&self, size: PxSize) -> PxSize {
        let w = self.gif_width.unwrap_or(size.width).min(size.width).max(2);
        let h = ((size.height as f64 * w as f64 / size.width.max(1) as f64).round() as u32).max(2);
        PxSize::new(w, h)
    }
}

/// Estimated size in bytes (FEATURES › 06 › Estimated size; 05 › Convert to GIF).
pub fn estimate_bytes(spec: &ExportSpec, has_system: bool, has_mic: bool) -> u64 {
    let secs = spec.length().as_secs_f64();
    let mb = match spec.format {
        Format::Gif => {
            let w = spec.gif_width.unwrap_or(640) as f64;
            secs * spec.gif_fps as f64 * (w / 480.0).powi(2) * 0.011
        }
        f => {
            let video = if f == Format::Webm { 0.3 } else { 0.42 } * spec.quality.factor();
            let audio: f64 = spec
                .audio
                .iter()
                .map(|&i| match (i, has_system, has_mic) {
                    (0, true, _) => 0.016,
                    _ => 0.012,
                })
                .sum();
            secs * (video + audio)
        }
    };
    (mb * 1024.0 * 1024.0) as u64
}

/// The FFmpeg command line for `spec`, progress on stdout.
pub fn export_args(spec: &ExportSpec) -> Vec<String> {
    let s = |v: &str| v.to_owned();
    let secs = |d: Duration| format!("{:.3}", d.as_secs_f64());
    let mut a = vec![
        s("-hide_banner"),
        s("-loglevel"),
        s("error"),
        s("-y"),
        s("-nostdin"),
        s("-progress"),
        s("pipe:1"),
        s("-nostats"),
        s("-ss"),
        secs(spec.start),
        s("-to"),
        secs(spec.end),
        s("-i"),
        spec.input.to_string_lossy().into_owned(),
    ];
    match spec.format {
        Format::Gif => {
            let scale = match spec.gif_width {
                Some(w) => format!("scale={w}:-2:flags=lanczos"),
                None => s("scale=iw:-2:flags=lanczos"),
            };
            a.extend([
                s("-filter_complex"),
                format!(
                    "[0:v]fps={},{scale},split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=bayer:bayer_scale=5",
                    spec.gif_fps
                ),
                s("-loop"),
                s(if spec.gif_loop { "0" } else { "-1" }),
            ]);
        }
        Format::Mp4 | Format::Webm => {
            a.extend([s("-map"), s("0:v:0")]);
            for i in &spec.audio {
                a.extend([s("-map"), format!("0:a:{i}")]);
            }
            if spec.format == Format::Mp4 {
                let crf = match spec.quality {
                    Quality::Original => "18",
                    Quality::High => "23",
                    Quality::Small => "30",
                };
                a.extend([
                    s("-c:v"),
                    s("libx264"),
                    s("-preset"),
                    s("veryfast"),
                    s("-crf"),
                    s(crf),
                    s("-pix_fmt"),
                    s("yuv420p"),
                ]);
                if !spec.audio.is_empty() {
                    a.extend([s("-c:a"), s("aac"), s("-b:a"), s("160k")]);
                }
                a.extend([s("-movflags"), s("+faststart")]);
            } else {
                let crf = match spec.quality {
                    Quality::Original => "28",
                    Quality::High => "34",
                    Quality::Small => "42",
                };
                a.extend([
                    s("-c:v"),
                    s("libvpx-vp9"),
                    s("-crf"),
                    s(crf),
                    s("-b:v"),
                    s("0"),
                    s("-deadline"),
                    s("realtime"),
                    s("-cpu-used"),
                    s("6"),
                    s("-row-mt"),
                    s("1"),
                ]);
                if !spec.audio.is_empty() {
                    a.extend([s("-c:a"), s("libopus"), s("-b:a"), s("128k")]);
                }
            }
        }
    }
    a.push(spec.output.to_string_lossy().into_owned());
    a
}

#[derive(Debug, Clone, PartialEq, Eq)]
pub enum JobState {
    Running,
    Done { bytes: u64 },
    Failed(String),
    Cancelled,
}

/// A running export. Poll [`ExportJob::progress`] and [`ExportJob::state`].
pub struct ExportJob {
    pub spec: ExportSpec,
    frames_done: Arc<AtomicU64>,
    state: Arc<Mutex<JobState>>,
    cancel: Arc<AtomicBool>,
    child: Arc<Mutex<Option<Child>>>,
}

impl ExportJob {
    pub fn start(spec: ExportSpec) -> Self {
        let job = Self {
            spec: spec.clone(),
            frames_done: Arc::new(AtomicU64::new(0)),
            state: Arc::new(Mutex::new(JobState::Running)),
            cancel: Arc::new(AtomicBool::new(false)),
            child: Arc::new(Mutex::new(None)),
        };
        let (frames, state, cancel, child_slot) = (
            job.frames_done.clone(),
            job.state.clone(),
            job.cancel.clone(),
            job.child.clone(),
        );
        std::thread::Builder::new()
            .name("recap-export".into())
            .spawn(move || {
                let set = |s: JobState| *state.lock().unwrap_or_else(|e| e.into_inner()) = s;
                if let Some(dir) = spec.output.parent()
                    && let Err(e) = std::fs::create_dir_all(dir)
                {
                    set(JobState::Failed(e.to_string()));
                    return;
                }
                let child = Command::new(ffmpeg())
                    .args(export_args(&spec))
                    .stdin(Stdio::null())
                    .stdout(Stdio::piped())
                    .stderr(Stdio::piped())
                    .spawn();
                let mut child = match child {
                    Ok(c) => c,
                    Err(e) => {
                        set(JobState::Failed(format!("could not start FFmpeg: {e}")));
                        return;
                    }
                };
                let stdout = child.stdout.take().expect("piped stdout");
                let mut stderr = child.stderr.take().expect("piped stderr");
                *child_slot.lock().unwrap_or_else(|e| e.into_inner()) = Some(child);
                // `frame=N` lines from -progress.
                for line in BufReader::new(stdout).lines().map_while(Result::ok) {
                    if let Some(n) = line
                        .strip_prefix("frame=")
                        .and_then(|v| v.trim().parse().ok())
                    {
                        frames.store(n, Ordering::Relaxed);
                    }
                }
                let mut err = String::new();
                let _ = std::io::Read::read_to_string(&mut stderr, &mut err);
                let status = child_slot
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .take()
                    .map(|mut c| c.wait());
                if cancel.load(Ordering::Relaxed) {
                    let _ = std::fs::remove_file(&spec.output);
                    set(JobState::Cancelled);
                    return;
                }
                match status {
                    Some(Ok(s)) if s.success() => {
                        let bytes = std::fs::metadata(&spec.output).map_or(0, |m| m.len());
                        set(JobState::Done { bytes });
                    }
                    _ => {
                        let _ = std::fs::remove_file(&spec.output);
                        set(JobState::Failed(if err.trim().is_empty() {
                            "FFmpeg failed".into()
                        } else {
                            err.trim().to_owned()
                        }));
                    }
                }
            })
            .expect("export thread");
        job
    }

    /// Frames written so far, and the total.
    pub fn progress(&self) -> (u64, u64) {
        let total = self.spec.frames();
        (self.frames_done.load(Ordering::Relaxed).min(total), total)
    }

    pub fn state(&self) -> JobState {
        self.state.lock().unwrap_or_else(|e| e.into_inner()).clone()
    }

    /// Stop; the partial file is deleted.
    pub fn cancel(&self) {
        self.cancel.store(true, Ordering::Relaxed);
        if let Some(c) = self
            .child
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .as_mut()
        {
            let _ = c.kill();
        }
    }
}

impl Drop for ExportJob {
    fn drop(&mut self) {
        if self.state() == JobState::Running {
            self.cancel();
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn spec(format: Format) -> ExportSpec {
        ExportSpec {
            input: "/in.mp4".into(),
            output: "/out.x".into(),
            start: Duration::from_millis(1200),
            end: Duration::from_millis(11_200),
            format,
            quality: Quality::High,
            gif_fps: 15,
            gif_width: Some(640),
            gif_loop: true,
            audio: vec![0, 1],
            source_fps: 30.0,
        }
    }

    #[test]
    fn mp4_keeps_range_and_tracks() {
        let a = export_args(&spec(Format::Mp4)).join(" ");
        assert!(a.contains("-ss 1.200 -to 11.200 -i /in.mp4"), "{a}");
        assert!(a.contains("-map 0:v:0 -map 0:a:0 -map 0:a:1"));
        assert!(a.contains("libx264") && a.contains("-crf 23") && a.contains("-c:a aac"));
    }

    #[test]
    fn webm_without_audio() {
        let mut s = spec(Format::Webm);
        s.audio.clear();
        let a = export_args(&s).join(" ");
        assert!(a.contains("libvpx-vp9") && !a.contains("-c:a"));
    }

    #[test]
    fn gif_palette_and_loop() {
        let mut s = spec(Format::Gif);
        let a = export_args(&s).join(" ");
        assert!(
            a.contains("fps=15,scale=640:-2") && a.contains("paletteuse") && a.contains("-loop 0")
        );
        assert!(!a.contains("-map"), "no audio in GIFs");
        s.gif_loop = false;
        assert!(export_args(&s).join(" ").contains("-loop -1"));
    }

    #[test]
    fn frames_and_sizes() {
        assert_eq!(spec(Format::Mp4).frames(), 300);
        assert_eq!(spec(Format::Gif).frames(), 150);
        let s = spec(Format::Gif);
        assert_eq!(s.gif_size(PxSize::new(1280, 896)), PxSize::new(640, 448));
        let full = ExportSpec {
            gif_width: None,
            ..s
        };
        assert_eq!(
            full.gif_size(PxSize::new(1280, 896)),
            PxSize::new(1280, 896)
        );
    }

    #[test]
    fn estimates_follow_the_mockup() {
        // GIF: 10 s × 15 fps × (640/480)² × 0.011 MB ≈ 2.93 MB.
        let mb = estimate_bytes(&spec(Format::Gif), true, true) as f64 / 1048576.0;
        assert!((mb - 2.933).abs() < 0.01, "{mb}");
        let mp4 = estimate_bytes(&spec(Format::Mp4), true, true);
        let mut no_audio = spec(Format::Mp4);
        no_audio.audio.clear();
        assert!(estimate_bytes(&no_audio, true, true) < mp4);
    }

    fn have_ffmpeg() -> bool {
        Command::new("ffmpeg")
            .arg("-version")
            .stdout(Stdio::null())
            .status()
            .is_ok()
    }

    /// A real export of a generated clip (skipped without FFmpeg).
    #[test]
    fn exports_gif_and_mp4_with_progress() {
        if !have_ffmpeg() {
            return;
        }
        let dir = tempfile::tempdir().unwrap();
        let input = dir.path().join("in.mp4");
        let ok = Command::new("ffmpeg")
            .args([
                "-v",
                "error",
                "-f",
                "lavfi",
                "-i",
                "testsrc=size=320x240:rate=30:duration=3",
            ])
            .args(["-f", "lavfi", "-i", "sine=duration=3"])
            .args([
                "-c:v",
                "libx264",
                "-pix_fmt",
                "yuv420p",
                "-c:a",
                "aac",
                "-shortest",
            ])
            .arg(&input)
            .status()
            .unwrap()
            .success();
        assert!(ok);
        let info = crate::probe::probe(&input).unwrap();
        assert_eq!(info.size, PxSize::new(320, 240));
        assert_eq!(info.audio.len(), 1);
        let strip = crate::probe::filmstrip(&input, &info, 4, PxSize::new(40, 30)).unwrap();
        assert_eq!(strip.size(), PxSize::new(160, 30));
        assert_eq!(crate::probe::waveform(&input, 0, 10).unwrap().len(), 10);

        for (format, name) in [
            (Format::Gif, "out.gif"),
            (Format::Mp4, "out.mp4"),
            (Format::Webm, "out.webm"),
        ] {
            let s = ExportSpec {
                input: input.clone(),
                output: dir.path().join(name),
                start: Duration::from_millis(500),
                end: Duration::from_millis(2500),
                format,
                quality: Quality::Small,
                gif_fps: 10,
                gif_width: Some(160),
                gif_loop: true,
                audio: vec![0],
                source_fps: info.fps,
            };
            let job = ExportJob::start(s.clone());
            let deadline = std::time::Instant::now() + Duration::from_secs(60);
            while job.state() == JobState::Running && std::time::Instant::now() < deadline {
                std::thread::sleep(Duration::from_millis(20));
            }
            assert!(
                matches!(job.state(), JobState::Done { bytes } if bytes > 0),
                "{name}: {:?}",
                job.state()
            );
            let out = crate::probe::probe(&s.output).unwrap();
            let secs = out.duration.as_secs_f64();
            assert!((1.7..2.4).contains(&secs), "{name} lasts {secs}");
            if format == Format::Gif {
                assert_eq!(out.size.width, 160);
            }
        }
    }

    #[test]
    fn cancel_removes_the_file() {
        if !have_ffmpeg() {
            return;
        }
        let dir = tempfile::tempdir().unwrap();
        let input = dir.path().join("in.mp4");
        Command::new("ffmpeg")
            .args([
                "-v",
                "error",
                "-f",
                "lavfi",
                "-i",
                "testsrc=size=1280x720:rate=30:duration=20",
            ])
            .args(["-c:v", "libx264", "-preset", "ultrafast"])
            .arg(&input)
            .status()
            .unwrap();
        let s = ExportSpec {
            input,
            output: dir.path().join("out.webm"),
            start: Duration::ZERO,
            end: Duration::from_secs(20),
            format: Format::Webm,
            quality: Quality::Original,
            gif_fps: 15,
            gif_width: None,
            gif_loop: true,
            audio: vec![],
            source_fps: 30.0,
        };
        let job = ExportJob::start(s.clone());
        std::thread::sleep(Duration::from_millis(300));
        job.cancel();
        let deadline = std::time::Instant::now() + Duration::from_secs(10);
        while job.state() == JobState::Running && std::time::Instant::now() < deadline {
            std::thread::sleep(Duration::from_millis(20));
        }
        assert_eq!(job.state(), JobState::Cancelled);
        assert!(!s.output.exists());
    }
}
