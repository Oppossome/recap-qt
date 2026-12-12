//! Exports (FEATURES › 06 › Export as, 05 › Convert to GIF): a range of a video to MP4,
//! WebM or GIF, run by FFmpeg as a background job with progress and cancel. Each job is its
//! own process, so several can run at once (two Trimmers, a GIF from a card).
//!
//! The estimates are the ones the mockups show (rough bytes per second for each format).

use recap_core::sync::MutexExt;
use std::io::{BufRead, BufReader};
use std::path::PathBuf;
use std::process::{Child, Stdio};
use std::sync::atomic::{AtomicBool, AtomicU64, Ordering};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use recap_core::PxSize;

use crate::probe::{AudioTrack, ffmpeg};
use crate::tool;

/// H.264 as recordings and MP4 exports are encoded, at quality `crf`.
pub(crate) fn h264_args(crf: u8) -> Vec<String> {
    ["-c:v", "libx264", "-preset", "veryfast", "-crf"]
        .map(str::to_owned)
        .into_iter()
        .chain([crf.to_string()])
        .chain(["-pix_fmt", "yuv420p"].map(str::to_owned))
        .collect()
}

/// AAC audio, and the MP4 index up front so players start at once.
pub(crate) const AAC_ARGS: [&str; 4] = ["-c:a", "aac", "-b:a", "160k"];
pub(crate) const FASTSTART_ARGS: [&str; 2] = ["-movflags", "+faststart"];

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
    /// GIF frame rate and width (at most the video's).
    pub gif_fps: u32,
    pub gif_width: u32,
    pub gif_loop: bool,
    /// Audio tracks to keep, MP4 / WebM only.
    pub audio: Vec<AudioTrack>,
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
        let w = self.gif_width.min(size.width).max(2);
        let h = ((size.height as f64 * w as f64 / size.width.max(1) as f64).round() as u32).max(2);
        PxSize::new(w, h)
    }
}

/// Estimated size in bytes (FEATURES › 06 › Estimated size; 05 › Convert to GIF).
pub fn estimate_bytes(spec: &ExportSpec) -> u64 {
    let secs = spec.length().as_secs_f64();
    let mb = match spec.format {
        Format::Gif => {
            let w = spec.gif_width as f64;
            secs * spec.gif_fps as f64 * (w / 480.0).powi(2) * 0.011
        }
        f => {
            let video = if f == Format::Webm { 0.3 } else { 0.42 } * spec.quality.factor();
            let audio: f64 = spec
                .audio
                .iter()
                .map(|t| if t.is_mic() { 0.012 } else { 0.016 })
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
            let scale = format!("scale={}:-2:flags=lanczos", spec.gif_width);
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
            for t in &spec.audio {
                a.extend([s("-map"), format!("0:a:{}", t.index)]);
            }
            if spec.format == Format::Mp4 {
                a.extend(h264_args(match spec.quality {
                    Quality::Original => 18,
                    Quality::High => 23,
                    Quality::Small => 30,
                }));
                if !spec.audio.is_empty() {
                    a.extend(AAC_ARGS.map(str::to_owned));
                }
                a.extend(FASTSTART_ARGS.map(str::to_owned));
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
                let set = |s: JobState| *state.locked() = s;
                if let Some(dir) = spec.output.parent()
                    && let Err(e) = std::fs::create_dir_all(dir)
                {
                    set(JobState::Failed(e.to_string()));
                    return;
                }
                let child = tool::command(ffmpeg())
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
                *child_slot.locked() = Some(child);
                // Cancelled while FFmpeg was starting, when there was nothing to kill yet.
                if cancel.load(Ordering::Relaxed)
                    && let Some(c) = child_slot.locked().as_mut()
                {
                    let _ = c.kill();
                }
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
                let status = child_slot.locked().take().map(|mut c| c.wait());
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
        self.state.locked().clone()
    }

    /// Stop; the partial file is deleted.
    pub fn cancel(&self) {
        self.cancel.store(true, Ordering::Relaxed);
        if let Some(c) = self.child.locked().as_mut() {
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
    use std::process::Command;

    fn spec(format: Format) -> ExportSpec {
        ExportSpec {
            input: "/in.mp4".into(),
            output: "/out.x".into(),
            start: Duration::from_millis(1200),
            end: Duration::from_millis(11_200),
            format,
            quality: Quality::High,
            gif_fps: 15,
            gif_width: 640,
            gif_loop: true,
            audio: vec![
                AudioTrack::titled(0, crate::probe::SYSTEM_AUDIO_TITLE),
                AudioTrack::titled(1, crate::probe::MICROPHONE_TITLE),
            ],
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
        let wide = ExportSpec {
            gif_width: 2000,
            ..s
        };
        assert_eq!(
            wide.gif_size(PxSize::new(1280, 896)),
            PxSize::new(1280, 896),
            "never wider than the video"
        );
    }

    #[test]
    fn estimates_follow_the_mockup() {
        let gif = estimate_bytes(&spec(Format::Gif));
        let mb = gif as f64 / 1048576.0;
        assert!((0.5..20.0).contains(&mb), "10 s of GIF: {mb} MB");
        let wider = ExportSpec {
            gif_width: 960,
            ..spec(Format::Gif)
        };
        let faster = ExportSpec {
            gif_fps: 24,
            ..spec(Format::Gif)
        };
        assert!(estimate_bytes(&wider) > gif);
        assert!(estimate_bytes(&faster) > gif);
        let mp4 = estimate_bytes(&spec(Format::Mp4));
        let mut no_audio = spec(Format::Mp4);
        no_audio.audio.clear();
        assert!(estimate_bytes(&no_audio) < mp4);
    }

    /// The dev shell, CI and the package's checks all have FFmpeg; elsewhere, say so.
    fn require_ffmpeg() {
        let found = Command::new("ffmpeg")
            .arg("-version")
            .stdout(Stdio::null())
            .status()
            .is_ok();
        assert!(
            found,
            "these tests run FFmpeg: put it on PATH (nix-shell does)"
        );
    }

    /// A real export of a generated clip.
    #[test]
    fn exports_gif_and_mp4_with_progress() {
        require_ffmpeg();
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
                gif_width: 160,
                gif_loop: true,
                audio: vec![AudioTrack::titled(0, "")],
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
        require_ffmpeg();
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
            gif_width: 320,
            gif_loop: true,
            audio: vec![],
            source_fps: 30.0,
        };
        let job = ExportJob::start(s.clone());
        std::thread::sleep(Duration::from_millis(300));
        job.cancel();
        // Long: the first start of FFmpeg or ffprobe can take half a minute on Windows, while
        // the virus scanner reads it, and std starts one process at a time.
        let deadline = std::time::Instant::now() + Duration::from_secs(90);
        while job.state() == JobState::Running && std::time::Instant::now() < deadline {
            std::thread::sleep(Duration::from_millis(20));
        }
        assert_eq!(job.state(), JobState::Cancelled);
        assert!(!s.output.exists());
    }
}
