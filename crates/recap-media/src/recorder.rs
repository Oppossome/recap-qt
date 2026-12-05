//! [`Recorder`]: one recording, from start to a saved MP4 (FEATURES › 04).
//!
//! FFmpeg runs as a process: video goes in on its stdin as raw frames, each audio source
//! through a FIFO as raw `f32` samples. One thread per pipe feeds it on a shared clock that
//! stops while paused, writing exactly `fps` frames and 48 000 samples per recorded second,
//! so audio and video stay in step across pauses, a muted microphone (silence is written)
//! and slow capture (the last frame repeats, missing audio becomes silence).

use std::io::Write;
use std::path::{Path, PathBuf};
use std::process::{Child, Command, Stdio};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use recap_capture::screencast::{PixelFormat, VideoFrame};
use recap_core::{AudioTracks, Frame, PxSize};

use crate::audio::{AudioCapture, CHANNELS, RATE, Ring};

#[derive(Debug, thiserror::Error)]
pub enum RecorderError {
    #[error("could not start FFmpeg ({0}); is it installed?")]
    Spawn(std::io::Error),
    #[error("could not set up the audio pipes: {0}")]
    Pipe(std::io::Error),
    #[error("FFmpeg failed: {0}")]
    Encoder(String),
}

/// What to record.
#[derive(Debug, Clone)]
pub struct RecordConfig {
    /// The MP4 to write (its folder is created).
    pub path: PathBuf,
    /// Frame size; both sides even (the encoder needs that).
    pub size: PxSize,
    pub fps: u32,
    pub system_audio: bool,
    pub mic: bool,
    /// The microphone (a PipeWire node name); `None` for the system default.
    pub mic_device: Option<String>,
    /// The FFmpeg binary (`ffmpeg` on the `PATH` by default).
    pub ffmpeg: PathBuf,
}

/// A finished recording.
#[derive(Debug, Clone)]
pub struct Recorded {
    pub path: PathBuf,
    pub size: PxSize,
    pub duration: Duration,
    pub bytes: u64,
    pub audio: AudioTracks,
    /// The last frame, for thumbnails.
    pub thumb: Option<Frame>,
}

/// Recording time that does not run while paused.
#[derive(Debug)]
struct Clock {
    origin: Instant,
    paused_total: Duration,
    paused_at: Option<Instant>,
}

impl Clock {
    fn new() -> Self {
        Self {
            origin: Instant::now(),
            paused_total: Duration::ZERO,
            paused_at: None,
        }
    }

    fn elapsed(&self) -> Duration {
        let now = self.paused_at.unwrap_or_else(Instant::now);
        now.duration_since(self.origin)
            .saturating_sub(self.paused_total)
    }

    fn pause(&mut self) {
        self.paused_at.get_or_insert_with(Instant::now);
    }

    fn resume(&mut self) {
        if let Some(at) = self.paused_at.take() {
            self.paused_total += at.elapsed();
        }
    }

    fn is_paused(&self) -> bool {
        self.paused_at.is_some()
    }
}

/// Where the newest frame comes from (the screencast's crop).
pub type FrameSource = Arc<dyn Fn() -> Option<Arc<VideoFrame>> + Send + Sync>;

/// State shared with the feeding threads.
struct Shared {
    clock: Mutex<Clock>,
    stop: AtomicBool,
    mic_muted: AtomicBool,
    last_frame: Mutex<Option<Arc<VideoFrame>>>,
}

impl Shared {
    fn elapsed(&self) -> (Duration, bool) {
        let c = self.clock.lock().unwrap_or_else(|e| e.into_inner());
        (c.elapsed(), c.is_paused())
    }
}

/// One FFmpeg run (a restart starts a new one).
struct Run {
    child: Child,
    threads: Vec<std::thread::JoinHandle<()>>,
    shared: Arc<Shared>,
    fifo_dir: PathBuf,
}

pub struct Recorder {
    config: RecordConfig,
    format: PixelFormat,
    frames: FrameSource,
    audio: AudioCapture,
    run: Option<Run>,
}

impl Recorder {
    /// Start recording. Waits briefly for the first frame to learn the pixel format.
    pub fn start(config: RecordConfig, frames: FrameSource) -> Result<Self, RecorderError> {
        let deadline = Instant::now() + Duration::from_secs(2);
        let format = loop {
            if let Some(f) = frames() {
                break f.format;
            }
            if Instant::now() > deadline {
                break PixelFormat::Rgba;
            }
            std::thread::sleep(Duration::from_millis(10));
        };
        let audio = AudioCapture::start(config.system_audio, config.mic, config.mic_device.clone());
        let mut r = Self {
            config,
            format,
            frames,
            audio,
            run: None,
        };
        r.run = Some(r.launch()?);
        Ok(r)
    }

    pub fn config(&self) -> &RecordConfig {
        &self.config
    }

    fn shared(&self) -> Option<&Arc<Shared>> {
        self.run.as_ref().map(|r| &r.shared)
    }

    /// Recorded time so far (pauses excluded).
    pub fn elapsed(&self) -> Duration {
        self.shared().map_or(Duration::ZERO, |s| s.elapsed().0)
    }

    pub fn is_paused(&self) -> bool {
        self.shared().is_some_and(|s| s.elapsed().1)
    }

    pub fn pause(&self) {
        if let Some(s) = self.shared() {
            s.clock.lock().unwrap_or_else(|e| e.into_inner()).pause();
        }
    }

    pub fn resume(&self) {
        if let Some(s) = self.shared() {
            s.clock.lock().unwrap_or_else(|e| e.into_inner()).resume();
        }
    }

    pub fn set_mic_muted(&self, muted: bool) {
        if let Some(s) = self.shared() {
            s.mic_muted.store(muted, Ordering::Relaxed);
        }
    }

    pub fn mic_muted(&self) -> bool {
        self.shared()
            .is_some_and(|s| s.mic_muted.load(Ordering::Relaxed))
    }

    /// Size of the file so far.
    pub fn bytes(&self) -> u64 {
        std::fs::metadata(&self.config.path).map_or(0, |m| m.len())
    }

    /// Meter levels 0–1: (system, mic). Zero for sources that are off, muted or paused.
    pub fn levels(&self) -> (f32, f32) {
        let paused = self.is_paused();
        let level = |r: &Option<Arc<Ring>>, muted: bool| {
            r.as_ref().map_or(0.0, |r| {
                r.decay();
                if paused || muted { 0.0 } else { r.level() }
            })
        };
        (
            level(&self.audio.system, false),
            level(&self.audio.mic, self.mic_muted()),
        )
    }

    /// Throw away what was recorded and start again from zero (unpaused).
    pub fn restart(&mut self) -> Result<(), RecorderError> {
        let muted = self.mic_muted();
        if let Some(run) = self.run.take() {
            abort(run);
        }
        let _ = std::fs::remove_file(&self.config.path);
        let run = self.launch()?;
        run.shared.mic_muted.store(muted, Ordering::Relaxed);
        self.run = Some(run);
        Ok(())
    }

    /// Throw the recording away.
    pub fn discard(mut self) {
        if let Some(run) = self.run.take() {
            abort(run);
        }
        let _ = std::fs::remove_file(&self.config.path);
    }

    /// Finish: flush everything to FFmpeg and wait for the MP4.
    pub fn stop(mut self) -> Result<Recorded, RecorderError> {
        let Some(mut run) = self.run.take() else {
            return Err(RecorderError::Encoder("not recording".into()));
        };
        let duration = run.shared.elapsed().0;
        run.shared.stop.store(true, Ordering::Relaxed);
        for t in run.threads.drain(..) {
            let _ = t.join();
        }
        let output = std::mem::replace(&mut run.child, dummy_child())
            .wait_with_output()
            .map_err(|e| RecorderError::Encoder(e.to_string()))?;
        let _ = std::fs::remove_dir_all(&run.fifo_dir);
        if !output.status.success() {
            let err = String::from_utf8_lossy(&output.stderr).trim().to_owned();
            return Err(RecorderError::Encoder(if err.is_empty() {
                output.status.to_string()
            } else {
                err
            }));
        }
        let thumb = run
            .shared
            .last_frame
            .lock()
            .unwrap_or_else(|e| e.into_inner())
            .take()
            .and_then(|f| Frame::new(f.size, f.to_rgba()).ok());
        Ok(Recorded {
            bytes: self.bytes(),
            path: self.config.path.clone(),
            size: self.config.size,
            duration,
            audio: AudioTracks {
                system: self.config.system_audio,
                mic: self.config.mic,
            },
            thumb,
        })
    }

    fn launch(&self) -> Result<Run, RecorderError> {
        let c = &self.config;
        if let Some(dir) = c.path.parent() {
            std::fs::create_dir_all(dir).map_err(RecorderError::Pipe)?;
        }
        let fifo_dir = fifo_dir();
        std::fs::create_dir_all(&fifo_dir).map_err(RecorderError::Pipe)?;
        let mut tracks: Vec<(PathBuf, Option<Arc<Ring>>, bool)> = Vec::new();
        if c.system_audio {
            tracks.push((
                fifo_dir.join("system.pcm"),
                self.audio.system.clone(),
                false,
            ));
        }
        if c.mic {
            tracks.push((fifo_dir.join("mic.pcm"), self.audio.mic.clone(), true));
        }
        for (path, ..) in &tracks {
            mkfifo(path).map_err(RecorderError::Pipe)?;
        }

        let args = ffmpeg_args(
            c,
            self.format,
            &tracks.iter().map(|t| t.0.clone()).collect::<Vec<_>>(),
        );
        let mut child = Command::new(&c.ffmpeg)
            .args(&args)
            .stdin(Stdio::piped())
            .stdout(Stdio::null())
            .stderr(Stdio::piped())
            .spawn()
            .map_err(RecorderError::Spawn)?;
        let stdin = child.stdin.take().expect("piped stdin");

        let shared = Arc::new(Shared {
            clock: Mutex::new(Clock::new()),
            stop: AtomicBool::new(false),
            mic_muted: AtomicBool::new(false),
            last_frame: Mutex::new(None),
        });
        let mut threads = Vec::new();
        threads.push(spawn_video(
            stdin,
            c.size,
            c.fps,
            self.format,
            self.frames.clone(),
            shared.clone(),
        ));
        for (path, ring, is_mic) in tracks {
            threads.push(spawn_audio(path, ring, is_mic, shared.clone()));
        }
        Ok(Run {
            child,
            threads,
            shared,
            fifo_dir,
        })
    }
}

impl Drop for Recorder {
    fn drop(&mut self) {
        if let Some(run) = self.run.take() {
            abort(run);
        }
    }
}

/// A placeholder after the real child was moved out.
fn dummy_child() -> Child {
    Command::new("true")
        .stdin(Stdio::null())
        .stdout(Stdio::null())
        .stderr(Stdio::null())
        .spawn()
        .expect("spawn true")
}

/// Stop FFmpeg without finishing the file.
fn abort(mut run: Run) {
    run.shared.stop.store(true, Ordering::Relaxed);
    let _ = run.child.kill();
    // Threads blocked on a pipe see it break once FFmpeg is gone. A FIFO writer still
    // waiting for FFmpeg to open it is released by opening the reading end ourselves.
    for entry in std::fs::read_dir(&run.fifo_dir)
        .into_iter()
        .flatten()
        .flatten()
    {
        let _ = std::fs::OpenOptions::new()
            .read(true)
            .custom_flags_nonblock()
            .open(entry.path());
    }
    for t in run.threads.drain(..) {
        let _ = t.join();
    }
    let _ = run.child.wait();
    let _ = std::fs::remove_dir_all(&run.fifo_dir);
}

trait NonBlock {
    fn custom_flags_nonblock(&mut self) -> &mut Self;
}

impl NonBlock for std::fs::OpenOptions {
    fn custom_flags_nonblock(&mut self) -> &mut Self {
        use std::os::unix::fs::OpenOptionsExt;
        self.custom_flags(libc::O_NONBLOCK)
    }
}

fn fifo_dir() -> PathBuf {
    static N: std::sync::atomic::AtomicU32 = std::sync::atomic::AtomicU32::new(0);
    recap_core::naming::runtime_dir()
        .join("recording")
        .join(format!(
            "{}-{}",
            std::process::id(),
            N.fetch_add(1, Ordering::Relaxed)
        ))
}

fn mkfifo(path: &Path) -> std::io::Result<()> {
    use std::os::unix::ffi::OsStrExt;
    let _ = std::fs::remove_file(path);
    let c = std::ffi::CString::new(path.as_os_str().as_bytes())
        .map_err(|e| std::io::Error::new(std::io::ErrorKind::InvalidInput, e))?;
    // SAFETY: a valid NUL-terminated path.
    if unsafe { libc::mkfifo(c.as_ptr(), 0o600) } != 0 {
        return Err(std::io::Error::last_os_error());
    }
    Ok(())
}

/// The FFmpeg command line: raw video on stdin, one raw audio FIFO per track.
pub fn ffmpeg_args(c: &RecordConfig, format: PixelFormat, audio: &[PathBuf]) -> Vec<String> {
    let s = |v: &str| v.to_owned();
    let mut a = vec![
        s("-hide_banner"),
        s("-loglevel"),
        s("error"),
        s("-y"),
        s("-f"),
        s("rawvideo"),
        s("-pix_fmt"),
        s(format.ffmpeg()),
        s("-video_size"),
        format!("{}x{}", c.size.width, c.size.height),
        s("-framerate"),
        c.fps.to_string(),
        s("-i"),
        s("pipe:0"),
    ];
    for path in audio {
        a.extend([
            s("-thread_queue_size"),
            s("1024"),
            s("-f"),
            s("f32le"),
            s("-ar"),
            RATE.to_string(),
            s("-ac"),
            CHANNELS.to_string(),
            s("-i"),
            path.to_string_lossy().into_owned(),
        ]);
    }
    a.extend([s("-map"), s("0:v")]);
    for i in 0..audio.len() {
        a.extend([s("-map"), format!("{}:a", i + 1)]);
    }
    a.extend([
        s("-c:v"),
        s("libx264"),
        s("-preset"),
        s("veryfast"),
        s("-crf"),
        s("23"),
        s("-pix_fmt"),
        s("yuv420p"),
        s("-g"),
        (c.fps * 2).to_string(),
    ]);
    if !audio.is_empty() {
        a.extend([s("-c:a"), s("aac"), s("-b:a"), s("160k")]);
        let mut i = 0;
        if c.system_audio {
            a.extend([format!("-metadata:s:a:{i}"), s("title=System audio")]);
            i += 1;
        }
        if c.mic {
            a.extend([format!("-metadata:s:a:{i}"), s("title=Microphone")]);
        }
    }
    a.extend([
        s("-movflags"),
        s("+faststart"),
        c.path.to_string_lossy().into_owned(),
    ]);
    a
}

/// How often the feeding threads look at the clock.
const TICK: Duration = Duration::from_millis(5);

fn spawn_video(
    mut stdin: std::process::ChildStdin,
    size: PxSize,
    fps: u32,
    format: PixelFormat,
    frames: FrameSource,
    shared: Arc<Shared>,
) -> std::thread::JoinHandle<()> {
    std::thread::Builder::new()
        .name("recap-rec-video".into())
        .spawn(move || {
            let frame_bytes = size.width as usize * size.height as usize * 4;
            let black = vec![0u8; frame_bytes];
            let mut written: u64 = 0;
            while !shared.stop.load(Ordering::Relaxed) {
                let (t, paused) = shared.elapsed();
                let due = (t.as_secs_f64() * fps as f64).floor() as u64 + 1;
                if paused || written >= due {
                    std::thread::sleep(TICK);
                    continue;
                }
                let latest = frames().filter(|f| f.size == size && f.format == format);
                if let Some(f) = &latest {
                    *shared.last_frame.lock().unwrap_or_else(|e| e.into_inner()) = Some(f.clone());
                }
                let last = shared
                    .last_frame
                    .lock()
                    .unwrap_or_else(|e| e.into_inner())
                    .clone();
                let data = last.as_ref().map_or(&black[..], |f| &f.data[..]);
                // Catch up with repeats if capture was slow (FFmpeg blocked, etc.).
                while written < due {
                    if stdin.write_all(data).is_err() {
                        return;
                    }
                    written += 1;
                }
            }
            // Closing stdin ends the video input.
        })
        .expect("video thread")
}

fn spawn_audio(
    path: PathBuf,
    ring: Option<Arc<Ring>>,
    is_mic: bool,
    shared: Arc<Shared>,
) -> std::thread::JoinHandle<()> {
    std::thread::Builder::new()
        .name("recap-rec-audio".into())
        .spawn(move || {
            // Blocks until FFmpeg opens its end.
            let Ok(mut pipe) = std::fs::OpenOptions::new().write(true).open(&path) else {
                return;
            };
            if shared.stop.load(Ordering::Relaxed) {
                return;
            }
            let per_second = (RATE * CHANNELS) as u64;
            let mut written: u64 = 0;
            let mut buf = Vec::new();
            while !shared.stop.load(Ordering::Relaxed) {
                let (t, paused) = shared.elapsed();
                if paused {
                    // Nothing recorded while paused; don't let audio pile up.
                    if let Some(r) = &ring {
                        r.clear();
                    }
                    std::thread::sleep(TICK);
                    continue;
                }
                // Whole frames only (both channels).
                let due = ((t.as_secs_f64() * per_second as f64) as u64) & !1;
                let need = due.saturating_sub(written) as usize;
                if need == 0 {
                    std::thread::sleep(TICK);
                    continue;
                }
                // A device a little behind: wait for it before filling the gap with
                // silence (without a ring there is nothing to wait for).
                let lag_ok = per_second as usize / 20;
                if let Some(r) = &ring {
                    let available = r.len();
                    if available < need && need - available < lag_ok {
                        std::thread::sleep(TICK);
                        continue;
                    }
                }
                let mut samples = ring.as_ref().map_or_else(Vec::new, |r| r.take(need));
                samples.resize(need, 0.0);
                if is_mic && shared.mic_muted.load(Ordering::Relaxed) {
                    samples.iter_mut().for_each(|s| *s = 0.0);
                }
                // Keep latency low: if the device ran ahead, drop the excess.
                if let Some(r) = &ring {
                    let excess = r.len().saturating_sub(per_second as usize / 5);
                    let _ = r.take(excess);
                }
                buf.clear();
                for s in &samples {
                    buf.extend_from_slice(&s.to_le_bytes());
                }
                if pipe.write_all(&buf).is_err() {
                    return;
                }
                written += need as u64;
            }
        })
        .expect("audio thread")
}

#[cfg(test)]
mod tests {
    use super::*;

    fn config(dir: &Path, audio: bool) -> RecordConfig {
        RecordConfig {
            path: dir.join("out.mp4"),
            size: PxSize::new(64, 48),
            fps: 30,
            system_audio: audio,
            mic: audio,
            mic_device: None,
            ffmpeg: "ffmpeg".into(),
        }
    }

    #[test]
    fn clock_skips_pauses() {
        let mut c = Clock::new();
        std::thread::sleep(Duration::from_millis(30));
        c.pause();
        let at_pause = c.elapsed();
        std::thread::sleep(Duration::from_millis(40));
        assert_eq!(c.elapsed(), at_pause);
        c.resume();
        std::thread::sleep(Duration::from_millis(10));
        let e = c.elapsed();
        assert!(
            e >= at_pause + Duration::from_millis(10) && e < at_pause + Duration::from_millis(35)
        );
    }

    #[test]
    fn command_line() {
        let dir = Path::new("/tmp/x");
        let a = ffmpeg_args(
            &config(dir, true),
            PixelFormat::Bgrx,
            &["/r/s".into(), "/r/m".into()],
        );
        let joined = a.join(" ");
        assert!(joined.contains("-pix_fmt bgr0 -video_size 64x48 -framerate 30 -i pipe:0"));
        assert!(joined.contains("-f f32le -ar 48000 -ac 2 -i /r/s"));
        assert!(joined.contains("-map 0:v -map 1:a -map 2:a"));
        assert!(joined.contains("-metadata:s:a:1 title=Microphone"));
        assert!(joined.ends_with("/tmp/x/out.mp4"));
        let silent = ffmpeg_args(&config(dir, false), PixelFormat::Rgba, &[]).join(" ");
        assert!(!silent.contains("-c:a"));
    }

    fn have_ffmpeg() -> bool {
        Command::new("ffmpeg")
            .arg("-version")
            .stdout(Stdio::null())
            .status()
            .is_ok()
    }

    fn probe(path: &Path) -> String {
        let out = Command::new("ffprobe")
            .args([
                "-v",
                "error",
                "-show_entries",
                "format=duration:stream=codec_type,codec_name,width,height",
            ])
            .args(["-of", "compact=p=0:nk=1"])
            .arg(path)
            .output()
            .expect("ffprobe");
        String::from_utf8_lossy(&out.stdout).into_owned()
    }

    fn duration_of(probe: &str) -> f64 {
        probe
            .lines()
            .last()
            .and_then(|l| l.trim().parse().ok())
            .unwrap_or(0.0)
    }

    fn source(size: PxSize) -> FrameSource {
        let frame = Arc::new(VideoFrame {
            size,
            format: PixelFormat::Rgba,
            data: vec![128; size.width as usize * size.height as usize * 4],
        });
        Arc::new(move || Some(frame.clone()))
    }

    /// Records with FFmpeg from the dev shell (skipped without it).
    #[test]
    fn records_paused_time_out_and_both_tracks() {
        if !have_ffmpeg() {
            eprintln!("ffmpeg not found; skipping");
            return;
        }
        // SAFETY: tests in this module do not read the variable concurrently with others.
        unsafe { std::env::set_var("RECAP_AUDIO", "silent") };
        let dir = tempfile::tempdir().unwrap();
        let cfg = config(dir.path(), true);
        let r = Recorder::start(cfg.clone(), source(cfg.size)).unwrap();
        std::thread::sleep(Duration::from_millis(600));
        r.pause();
        std::thread::sleep(Duration::from_millis(600));
        r.resume();
        std::thread::sleep(Duration::from_millis(600));
        let done = r.stop().unwrap();
        assert!(done.bytes > 0);
        assert_eq!(done.thumb.unwrap().size(), cfg.size);
        let p = probe(&done.path);
        assert!(p.contains("h264|video|64|48"), "{p}");
        assert_eq!(p.matches("aac|audio").count(), 2, "{p}");
        let d = duration_of(&p);
        assert!(
            (1.0..1.6).contains(&d),
            "duration {d}: the pause is not recorded\n{p}"
        );
    }

    #[test]
    fn restart_and_discard_remove_what_was_recorded() {
        if !have_ffmpeg() {
            return;
        }
        let dir = tempfile::tempdir().unwrap();
        let cfg = config(dir.path(), false);
        let mut r = Recorder::start(cfg.clone(), source(cfg.size)).unwrap();
        std::thread::sleep(Duration::from_millis(500));
        r.restart().unwrap();
        assert!(
            r.elapsed() < Duration::from_millis(200),
            "clock back to zero"
        );
        std::thread::sleep(Duration::from_millis(300));
        r.discard();
        assert!(!cfg.path.exists());
    }
}
