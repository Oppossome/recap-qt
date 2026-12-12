//! System audio and microphone capture (FEATURES › 04 › While recording), through PipeWire
//! on Linux and WASAPI on Windows.
//!
//! Two sources, both as 48 kHz stereo `f32`: what the default output plays (system audio)
//! and the default input (microphone). Samples go into a [`Ring`] per source; the recorder
//! takes them at its own pace, and the meters read each ring's level.

#[cfg_attr(target_os = "linux", path = "pipewire.rs")]
#[cfg_attr(windows, path = "wasapi.rs")]
mod platform;

use recap_core::sync::MutexExt;
use std::collections::VecDeque;
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::{Arc, Mutex};

pub const RATE: u32 = 48_000;
pub const CHANNELS: u32 = 2;
/// At most this much audio waits in a ring (older samples are dropped).
const RING_SECONDS: usize = 2;

/// Interleaved stereo samples from one source, plus its current level.
#[derive(Debug, Default)]
pub struct Ring {
    samples: Mutex<VecDeque<f32>>,
    /// Peak level 0–1 (as `f32` bits), decaying between buffers.
    level: AtomicU32,
}

impl Ring {
    pub fn new() -> Arc<Self> {
        Arc::new(Self::default())
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, VecDeque<f32>> {
        self.samples.locked()
    }

    /// Add samples (interleaved stereo) and update the level.
    pub fn push(&self, samples: &[f32]) {
        let peak = samples.iter().fold(0f32, |m, s| m.max(s.abs())).min(1.0);
        self.append(peak, samples.iter().copied());
    }

    /// `n` samples of silence.
    #[cfg(windows)]
    pub fn push_silence(&self, n: usize) {
        self.append(0.0, std::iter::repeat_n(0.0, n));
    }

    fn append(&self, peak: f32, samples: impl Iterator<Item = f32>) {
        let old = f32::from_bits(self.level.load(Ordering::Relaxed));
        self.level
            .store(peak.max(old * 0.85).to_bits(), Ordering::Relaxed);
        let mut q = self.lock();
        q.extend(samples);
        let max = RATE as usize * CHANNELS as usize * RING_SECONDS;
        let excess = q.len().saturating_sub(max);
        q.drain(..excess);
    }

    /// Take up to `n` samples (interleaved values, not frames).
    pub fn take(&self, n: usize) -> Vec<f32> {
        let mut q = self.lock();
        let n = n.min(q.len());
        q.drain(..n).collect()
    }

    pub fn len(&self) -> usize {
        self.lock().len()
    }

    pub fn is_empty(&self) -> bool {
        self.len() == 0
    }

    /// Drop everything waiting (pause).
    pub fn clear(&self) {
        self.lock().clear();
    }

    /// Current peak level, 0–1.
    pub fn level(&self) -> f32 {
        f32::from_bits(self.level.load(Ordering::Relaxed))
    }

    /// Let the meter fall when no buffers arrive.
    pub fn decay(&self) {
        let old = f32::from_bits(self.level.load(Ordering::Relaxed));
        self.level.store((old * 0.8).to_bits(), Ordering::Relaxed);
    }
}

/// Running capture of the selected sources. Dropping it stops capturing.
pub struct AudioCapture {
    pub system: Option<Arc<Ring>>,
    pub mic: Option<Arc<Ring>>,
    /// Why a source records silence (Windows: the microphone is blocked), for a toast.
    pub problem: Option<String>,
    _capture: Option<platform::Capture>,
}

impl AudioCapture {
    /// Start capturing. Where audio cannot be captured (CI) the rings stay empty: the
    /// recording gets silent tracks rather than failing.
    /// `mic_device`: a PipeWire node name on Linux or an endpoint id on Windows (Settings ›
    /// Recording › Microphone), or the default.
    pub fn start(system: bool, mic: bool, mic_device: Option<String>) -> Self {
        let system = system.then(Ring::new);
        let mic = mic.then(Ring::new);
        let wanted = (system.is_some() || mic.is_some())
            && std::env::var_os("RECAP_AUDIO").is_none_or(|v| v != "silent");
        let capture = wanted
            .then(|| platform::start(system.clone(), mic.clone(), mic_device))
            .flatten();
        Self {
            system,
            mic,
            problem: capture.as_ref().and_then(platform::Capture::problem),
            _capture: capture,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ring_keeps_order_and_level() {
        let r = Ring::new();
        r.push(&[0.1, -0.5, 0.2, 0.0]);
        assert_eq!(r.len(), 4);
        assert!((r.level() - 0.5).abs() < 1e-6);
        assert_eq!(r.take(3), [0.1, -0.5, 0.2]);
        assert_eq!(r.take(10), [0.0]);
        r.decay();
        assert!(r.level() < 0.5);
    }

    #[test]
    fn ring_drops_the_oldest_past_its_capacity() {
        let r = Ring::new();
        let max = RATE as usize * CHANNELS as usize * RING_SECONDS;
        r.push(&vec![0.0; max]);
        r.push(&[1.0; 4]);
        assert_eq!(r.len(), max);
        let all = r.take(max);
        assert_eq!(&all[max - 4..], &[1.0; 4]);
    }
}
