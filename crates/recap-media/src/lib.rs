//! Recording, probing and export (architecture §04 › recap-media).
//!
//! Recording: frames come from a screencast (`recap_capture::screencast`), system audio and
//! the microphone from [`audio`]; [`recorder::Recorder`] feeds them to FFmpeg on
//! a clock that skips pauses, which writes H.264 video with one AAC track per audio source.
//!
//! FFmpeg 9 is newer than the Rust bindings support, so it runs as a process (the fallback
//! the architecture allows); everything around it stays in-process.

pub mod audio;
pub mod export;
#[cfg_attr(target_os = "linux", path = "pcm_pipe_fifo.rs")]
#[cfg_attr(windows, path = "pcm_pipe_win32.rs")]
mod pcm_pipe;
pub mod probe;
pub mod recorder;
mod tool;

pub use export::{ExportJob, ExportSpec, Format, JobState, Quality};
pub use probe::{AudioTrack, MediaInfo};
pub use recorder::{RecordConfig, Recorded, Recorder, RecorderError};
