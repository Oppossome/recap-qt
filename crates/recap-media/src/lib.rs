//! Recording, and later probing and export (architecture §04 › recap-media).
//!
//! Recording: frames come from a [`recap_capture::screencast::Screencast`], system audio and
//! the microphone from PipeWire ([`audio`]); [`recorder::Recorder`] feeds them to FFmpeg on
//! a clock that skips pauses, which writes H.264 video with one AAC track per audio source.
//!
//! FFmpeg 9 is newer than the Rust bindings support, so it runs as a process (the fallback
//! the architecture allows); everything around it stays in-process.

pub mod audio;
pub mod export;
pub mod probe;
pub mod recorder;

pub use audio::{AudioCapture, Ring};
pub use export::{ExportJob, ExportSpec, Format, JobState, Quality};
pub use probe::{AudioTrack, MediaInfo};
pub use recorder::{RecordConfig, Recorded, Recorder, RecorderError};
