//! System audio and microphone capture through PipeWire (FEATURES › 04 › While recording).
//!
//! Two capture streams, both converted by PipeWire to 48 kHz stereo `f32`: the monitor of
//! the default output (system audio) and the default input (microphone). Samples go into a
//! [`Ring`] per source; the recorder takes them at its own pace, and the meters read each
//! ring's level.

use std::collections::VecDeque;
use std::sync::atomic::{AtomicU32, Ordering};
use std::sync::{Arc, Mutex};

use pipewire as pw;
use pw::spa;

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
        self.samples.lock().unwrap_or_else(|e| e.into_inner())
    }

    /// Add samples (interleaved stereo) and update the level.
    pub fn push(&self, samples: &[f32]) {
        let peak = samples.iter().fold(0f32, |m, s| m.max(s.abs())).min(1.0);
        let old = f32::from_bits(self.level.load(Ordering::Relaxed));
        self.level
            .store(peak.max(old * 0.85).to_bits(), Ordering::Relaxed);
        let mut q = self.lock();
        q.extend(samples.iter().copied());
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
    stop: Option<pw::channel::Sender<()>>,
    thread: Option<std::thread::JoinHandle<()>>,
}

impl AudioCapture {
    /// Start capturing. Without PipeWire (CI) the rings stay empty: the recording gets
    /// silent tracks rather than failing.
    /// `mic_device`: a PipeWire node name (Settings › Recording › Microphone), or the default.
    pub fn start(system: bool, mic: bool, mic_device: Option<String>) -> Self {
        let system = system.then(Ring::new);
        let mic = mic.then(Ring::new);
        let mut capture = Self {
            system: system.clone(),
            mic: mic.clone(),
            stop: None,
            thread: None,
        };
        if (system.is_none() && mic.is_none())
            || std::env::var_os("RECAP_AUDIO").is_some_and(|v| v == "silent")
        {
            return capture;
        }
        let (tx, rx) = pw::channel::channel::<()>();
        let thread = std::thread::Builder::new()
            .name("recap-audio".into())
            .spawn(move || {
                if let Err(e) = run(system, mic, mic_device, rx) {
                    eprintln!("recap: audio capture unavailable ({e}); recording silence");
                }
            });
        match thread {
            Ok(t) => {
                capture.stop = Some(tx);
                capture.thread = Some(t);
            }
            Err(e) => eprintln!("recap: audio capture thread: {e}"),
        }
        capture
    }
}

impl Drop for AudioCapture {
    fn drop(&mut self) {
        if let Some(tx) = self.stop.take() {
            let _ = tx.send(());
        }
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

fn format_param() -> Vec<u8> {
    let mut info = spa::param::audio::AudioInfoRaw::new();
    info.set_format(spa::param::audio::AudioFormat::F32LE);
    info.set_rate(RATE);
    info.set_channels(CHANNELS);
    let obj = spa::pod::Object {
        type_: spa::utils::SpaTypes::ObjectParamFormat.as_raw(),
        id: spa::param::ParamType::EnumFormat.as_raw(),
        properties: info.into(),
    };
    spa::pod::serialize::PodSerializer::serialize(
        std::io::Cursor::new(Vec::new()),
        &spa::pod::Value::Object(obj),
    )
    .expect("audio format pod")
    .0
    .into_inner()
}

fn run(
    system: Option<Arc<Ring>>,
    mic: Option<Arc<Ring>>,
    mic_device: Option<String>,
    stop: pw::channel::Receiver<()>,
) -> Result<(), pw::Error> {
    pw::init();
    let mainloop = pw::main_loop::MainLoopRc::new(None)?;
    let context = pw::context::ContextRc::new(&mainloop, None)?;
    let core = context.connect_rc(None)?;
    let _stop = stop.attach(mainloop.loop_(), {
        let mainloop = mainloop.clone();
        move |()| mainloop.quit()
    });

    let param = format_param();
    let mut keep = Vec::new();
    for (ring, monitor) in [(system, true), (mic, false)] {
        let Some(ring) = ring else { continue };
        let mut props = pw::properties::properties! {
            *pw::keys::MEDIA_TYPE => "Audio",
            *pw::keys::MEDIA_CATEGORY => "Capture",
            *pw::keys::MEDIA_ROLE => "Production",
            *pw::keys::NODE_NAME => if monitor { "recap-system-audio" } else { "recap-microphone" },
        };
        if monitor {
            props.insert(*pw::keys::STREAM_CAPTURE_SINK, "true");
        } else if let Some(device) = &mic_device {
            // PW_KEY_TARGET_OBJECT (not exported by the pipewire crate at this version).
            props.insert("target.object", device.as_str());
        }
        let stream = pw::stream::StreamRc::new(core.clone(), "recap-audio", props)?;
        let listener = stream
            .add_local_listener_with_user_data(ring)
            .process(|stream, ring| {
                let Some(mut buffer) = stream.dequeue_buffer() else {
                    return;
                };
                let Some(data) = buffer.datas_mut().first_mut() else {
                    return;
                };
                let (offset, size) = {
                    let c = data.chunk();
                    (c.offset() as usize, c.size() as usize)
                };
                if let Some(bytes) = data.data()
                    && offset + size <= bytes.len()
                {
                    let samples: Vec<f32> = bytes[offset..offset + size]
                        .as_chunks::<4>()
                        .0
                        .iter()
                        .map(|b| f32::from_le_bytes(*b))
                        .collect();
                    ring.push(&samples);
                }
            })
            .register()?;
        let mut params = [spa::pod::Pod::from_bytes(&param).expect("audio format pod")];
        stream.connect(
            spa::utils::Direction::Input,
            None,
            pw::stream::StreamFlags::AUTOCONNECT
                | pw::stream::StreamFlags::MAP_BUFFERS
                | pw::stream::StreamFlags::RT_PROCESS,
            &mut params,
        )?;
        keep.push((stream, listener));
    }
    mainloop.run();
    for (stream, _) in &keep {
        let _ = stream.disconnect();
    }
    Ok(())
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
