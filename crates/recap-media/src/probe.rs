//! What the Trimmer needs to know about a video (FEATURES › 06): [`probe`] for duration,
//! size, frame rate and audio tracks, [`filmstrip`] for the timeline's frames and
//! [`waveform`] for each audio lane. All through `ffprobe` / `ffmpeg`. Blocking.

use std::path::{Path, PathBuf};
use std::process::Stdio;
use std::time::Duration;

use recap_core::{Frame, PxSize};

use crate::tool;

#[derive(Debug, thiserror::Error)]
pub enum ProbeError {
    #[error("could not run {0} ({1}); is FFmpeg installed?")]
    Spawn(&'static str, std::io::Error),
    #[error("could not read {0}: {1}")]
    Read(PathBuf, String),
}

/// Titles of the audio tracks Recap records, in the order it writes them.
pub const SYSTEM_AUDIO_TITLE: &str = "System audio";
pub const MICROPHONE_TITLE: &str = "Microphone";

/// One audio track of a recording, in file order.
#[derive(Debug, Clone, PartialEq, Eq)]
pub struct AudioTrack {
    /// 0-based among the audio tracks (`0:a:N`).
    pub index: usize,
    /// Its title: `System audio`, `Microphone`, or empty.
    pub title: String,
    mic: bool,
}

impl AudioTrack {
    /// A track of a file whose tracks are titled.
    pub fn titled(index: usize, title: &str) -> Self {
        Self {
            index,
            mic: title.eq_ignore_ascii_case(MICROPHONE_TITLE),
            title: title.to_owned(),
        }
    }

    /// The microphone track. Recap's own tracks are titled; in untitled files the second
    /// track is taken to be the microphone.
    pub fn is_mic(&self) -> bool {
        self.mic
    }
}

/// A stream's title. The MP4 muxer stores it as `name`; other containers as `title`.
fn title(stream: &serde_json::Value) -> String {
    ["/tags/title", "/tags/name"]
        .iter()
        .find_map(|p| stream.pointer(p)?.as_str())
        .unwrap_or_default()
        .to_owned()
}

#[derive(Debug, Clone, PartialEq)]
pub struct MediaInfo {
    pub duration: Duration,
    pub size: PxSize,
    pub fps: f64,
    pub audio: Vec<AudioTrack>,
    pub bytes: u64,
}

pub fn ffprobe() -> PathBuf {
    std::env::var_os("RECAP_FFPROBE").map_or_else(|| "ffprobe".into(), PathBuf::from)
}

pub fn ffmpeg() -> PathBuf {
    std::env::var_os("RECAP_FFMPEG").map_or_else(|| "ffmpeg".into(), PathBuf::from)
}

/// `30000/1001` → 29.97.
fn rate(s: &str) -> Option<f64> {
    let (n, d) = s.split_once('/').unwrap_or((s, "1"));
    let (n, d): (f64, f64) = (n.parse().ok()?, d.parse().ok()?);
    (d > 0.0 && n > 0.0).then(|| n / d)
}

/// Parse `ffprobe -show_format -show_streams -of json` output.
pub fn parse_probe(json: &str, bytes: u64) -> Option<MediaInfo> {
    let v: serde_json::Value = serde_json::from_str(json).ok()?;
    let streams = v.get("streams")?.as_array()?;
    let video = streams
        .iter()
        .find(|s| s.get("codec_type").and_then(|t| t.as_str()) == Some("video"))?;
    let size = PxSize::new(
        video.get("width")?.as_u64()? as u32,
        video.get("height")?.as_u64()? as u32,
    );
    let fps = ["avg_frame_rate", "r_frame_rate"]
        .iter()
        .find_map(|k| rate(video.get(*k)?.as_str()?))
        .unwrap_or(30.0);
    let secs = |o: &serde_json::Value| o.get("duration")?.as_str()?.parse::<f64>().ok();
    let duration = v
        .get("format")
        .and_then(secs)
        .or_else(|| secs(video))
        .unwrap_or(0.0);
    let titles: Vec<String> = streams
        .iter()
        .filter(|s| s.get("codec_type").and_then(|t| t.as_str()) == Some("audio"))
        .map(title)
        .collect();
    let titled = titles.iter().any(|t| !t.is_empty());
    let audio = titles
        .into_iter()
        .enumerate()
        .map(|(index, title)| match titled {
            true => AudioTrack::titled(index, &title),
            false => AudioTrack {
                index,
                mic: index == 1,
                title,
            },
        })
        .collect();
    Some(MediaInfo {
        duration: Duration::from_secs_f64(duration.max(0.0)),
        size,
        fps,
        audio,
        bytes,
    })
}

pub fn probe(path: &Path) -> Result<MediaInfo, ProbeError> {
    let out = tool::command(ffprobe())
        .args([
            "-v",
            "error",
            "-show_format",
            "-show_streams",
            "-of",
            "json",
        ])
        .arg(path)
        .stdin(Stdio::null())
        .output()
        .map_err(|e| ProbeError::Spawn("ffprobe", e))?;
    if !out.status.success() {
        return Err(ProbeError::Read(
            path.to_owned(),
            String::from_utf8_lossy(&out.stderr).trim().to_owned(),
        ));
    }
    let bytes = std::fs::metadata(path).map_or(0, |m| m.len());
    parse_probe(&String::from_utf8_lossy(&out.stdout), bytes)
        .ok_or_else(|| ProbeError::Read(path.to_owned(), "no video stream".into()))
}

/// `count` frames spread over the video, each scaled to `frame` (exact size), side by side
/// in one image.
pub fn filmstrip(
    path: &Path,
    info: &MediaInfo,
    count: u32,
    frame: PxSize,
) -> Result<Frame, ProbeError> {
    let count = count.max(1);
    let secs = info.duration.as_secs_f64().max(0.04);
    let (w, h) = (frame.width.max(2) & !1, frame.height.max(2) & !1);
    let out = tool::command(ffmpeg())
        .args(["-v", "error", "-i"])
        .arg(path)
        .args([
            "-vf",
            &format!(
                "fps={:.6},scale={w}:{h}:force_original_aspect_ratio=increase,crop={w}:{h},tile={count}x1",
                count as f64 / secs
            ),
            "-frames:v",
            "1",
            "-f",
            "rawvideo",
            "-pix_fmt",
            "rgba",
            "pipe:1",
        ])
        .stdin(Stdio::null())
        .output()
        .map_err(|e| ProbeError::Spawn("ffmpeg", e))?;
    let strip = PxSize::new(w * count, h);
    let need = strip.width as usize * strip.height as usize * 4;
    if out.stdout.len() < need {
        return Err(ProbeError::Read(
            path.to_owned(),
            format!("filmstrip: {}", String::from_utf8_lossy(&out.stderr).trim()),
        ));
    }
    let mut data = out.stdout;
    data.truncate(need);
    Frame::new(strip, data).map_err(|e| ProbeError::Read(path.to_owned(), e.to_string()))
}

/// Peak level (0–1) of audio track `track` in each of `buckets` equal slices.
pub fn waveform(path: &Path, track: usize, buckets: usize) -> Result<Vec<f32>, ProbeError> {
    const RATE: usize = 8000;
    let out = tool::command(ffmpeg())
        .args(["-v", "error", "-i"])
        .arg(path)
        .args([
            "-map",
            &format!("0:a:{track}"),
            "-ac",
            "1",
            "-ar",
            &RATE.to_string(),
            "-f",
            "f32le",
            "pipe:1",
        ])
        .stdin(Stdio::null())
        .output()
        .map_err(|e| ProbeError::Spawn("ffmpeg", e))?;
    let samples: Vec<f32> = out
        .stdout
        .as_chunks::<4>()
        .0
        .iter()
        .map(|b| f32::from_le_bytes(*b))
        .collect();
    Ok(peaks(&samples, buckets))
}

/// Split into `buckets` slices and keep each slice's peak.
pub fn peaks(samples: &[f32], buckets: usize) -> Vec<f32> {
    let buckets = buckets.max(1);
    if samples.is_empty() {
        return vec![0.0; buckets];
    }
    (0..buckets)
        .map(|i| {
            let a = i * samples.len() / buckets;
            let b = ((i + 1) * samples.len() / buckets)
                .max(a + 1)
                .min(samples.len());
            samples[a..b]
                .iter()
                .fold(0f32, |m, s| m.max(s.abs()))
                .min(1.0)
        })
        .collect()
}

#[cfg(test)]
mod tests {
    use super::*;

    const JSON: &str = r#"{
      "streams": [
        {"codec_type": "video", "width": 1280, "height": 720, "avg_frame_rate": "30/1"},
        {"codec_type": "audio", "tags": {"title": "System audio"}},
        {"codec_type": "audio", "tags": {"title": "Microphone"}}
      ],
      "format": {"duration": "14.200000"}
    }"#;

    #[test]
    fn parses_probe_output() {
        let i = parse_probe(JSON, 1234).unwrap();
        assert_eq!(i.size, PxSize::new(1280, 720));
        assert_eq!(i.fps, 30.0);
        assert_eq!(i.duration, Duration::from_millis(14_200));
        assert_eq!(i.audio.len(), 2);
        assert!(!i.audio[0].is_mic() && i.audio[1].is_mic());
        assert_eq!(i.bytes, 1234);
        assert!(parse_probe(r#"{"streams": []}"#, 0).is_none());
    }

    #[test]
    fn mp4_names_and_untitled_tracks() {
        // The MP4 muxer reports titles as `name`.
        let named = JSON.replace(r#""title""#, r#""name""#);
        let i = parse_probe(&named, 0).unwrap();
        assert_eq!(i.audio[0].title, "System audio");
        assert!(!i.audio[0].is_mic() && i.audio[1].is_mic());
        // No titles: the second track is the microphone.
        let untitled = JSON
            .replace(r#""tags": {"title": "System audio"}"#, r#""x": 1"#)
            .replace(r#""tags": {"title": "Microphone"}"#, r#""x": 1"#);
        let i = parse_probe(&untitled, 0).unwrap();
        assert!(i.audio[0].title.is_empty());
        assert!(!i.audio[0].is_mic() && i.audio[1].is_mic());
    }

    #[test]
    fn frame_rates() {
        assert!((rate("30000/1001").unwrap() - 29.97).abs() < 0.01);
        assert_eq!(rate("0/0"), None);
    }

    #[test]
    fn peaks_per_bucket() {
        assert_eq!(peaks(&[0.1, -0.5, 0.2, 0.9], 2), [0.5, 0.9]);
        assert_eq!(peaks(&[], 3), [0.0; 3]);
        assert_eq!(peaks(&[0.3], 4).len(), 4);
    }
}
