//! System audio and microphone capture on Windows (docs/03-windows §06): WASAPI in shared
//! mode, one thread per source.
//!
//! - **System audio** is the default output, read back (loopback). It sends nothing while
//!   nothing plays; the recorder fills such gaps with silence.
//! - **Microphone**: the chosen input (an endpoint id, as Qt's `MediaDevices` lists it), or
//!   the default one.
//!
//! Windows converts to 48 kHz stereo `f32`, the format the rings hold. When a device goes
//! away (headphones unplugged) the stream ends: the thread opens the source again, which
//! for a default device is the new default, and a chosen microphone records silence until
//! it returns. A default that changes while its old device is still there is followed too.

use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::{Arc, mpsc};
use std::thread::JoinHandle;
use std::time::{Duration, Instant};

use windows::Win32::Foundation::E_ACCESSDENIED;
use windows::Win32::Media::Audio::{
    AUDCLNT_BUFFERFLAGS_SILENT, AUDCLNT_SHAREMODE_SHARED, AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM,
    AUDCLNT_STREAMFLAGS_LOOPBACK, AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY, IAudioCaptureClient,
    IAudioClient, IMMDevice, IMMDeviceEnumerator, MMDeviceEnumerator, WAVEFORMATEX, eCapture,
    eConsole, eRender,
};
use windows::Win32::System::Com::{
    CLSCTX_ALL, COINIT_MULTITHREADED, CoCreateInstance, CoInitializeEx, CoTaskMemFree,
    CoUninitialize,
};
use windows::core::HSTRING;

use super::{CHANNELS, RATE, Ring};

/// `WAVE_FORMAT_IEEE_FLOAT`.
const FLOAT: u16 = 3;
/// How much Windows buffers for us, in 100 ns units: plenty for a 10 ms poll.
const BUFFER: i64 = 2_000_000;
const POLL: Duration = Duration::from_millis(10);
/// How often to look for a new default device, or retry one that is missing.
const RECHECK: Duration = Duration::from_secs(1);

/// The running capture threads. Dropping it stops them.
pub struct Capture {
    stop: Arc<AtomicBool>,
    threads: Vec<JoinHandle<()>>,
    problem: Option<String>,
}

impl Capture {
    /// Why a source records silence, for the user: a sentence.
    pub fn problem(&self) -> Option<String> {
        self.problem.clone()
    }
}

impl Drop for Capture {
    fn drop(&mut self) {
        self.stop.store(true, Ordering::Relaxed);
        // Wake a thread waiting to retry (sleep_unless).
        for t in &self.threads {
            t.thread().unpark();
        }
        for t in self.threads.drain(..) {
            let _ = t.join();
        }
    }
}

enum Source {
    System,
    /// A microphone endpoint id, or the default.
    Mic(Option<String>),
}

pub fn start(
    system: Option<Arc<Ring>>,
    mic: Option<Arc<Ring>>,
    mic_device: Option<String>,
) -> Option<Capture> {
    let stop = Arc::new(AtomicBool::new(false));
    let mut threads = Vec::new();
    let mut first = Vec::new();
    let sources = [
        (system, Source::System),
        (mic, Source::Mic(mic_device.filter(|d| !d.is_empty()))),
    ];
    for (ring, source) in sources {
        let Some(ring) = ring else { continue };
        let (tx, rx) = mpsc::channel();
        let stop = stop.clone();
        let name = match source {
            Source::System => "recap-audio-system",
            Source::Mic(_) => "recap-audio-mic",
        };
        if let Ok(t) = std::thread::Builder::new()
            .name(name.into())
            .spawn(move || run(source, ring, stop, tx))
        {
            threads.push(t);
            first.push(rx);
        }
    }
    // Opening takes a few milliseconds; wait, so a refusal can be shown at once.
    let problem = first
        .iter()
        .filter_map(|rx| rx.recv_timeout(Duration::from_secs(2)).ok().flatten())
        .next();
    Some(Capture {
        stop,
        threads,
        problem,
    })
}

/// One source until `stop`: open, read, and open again whenever the stream ends.
fn run(
    source: Source,
    ring: Arc<Ring>,
    stop: Arc<AtomicBool>,
    first: mpsc::Sender<Option<String>>,
) {
    // SAFETY: COM for this thread, undone at its end.
    let com = unsafe { CoInitializeEx(None, COINIT_MULTITHREADED) }.is_ok();
    // SAFETY: a plain COM call; the enumerator is released before COM is undone.
    let devices: windows::core::Result<IMMDeviceEnumerator> =
        unsafe { CoCreateInstance(&MMDeviceEnumerator, None, CLSCTX_ALL) };
    let mut first = Some(first);
    let mut said = None;
    while !stop.load(Ordering::Relaxed) {
        let opened = devices.clone().and_then(|d| Stream::open(&d, &source));
        match opened {
            Ok(stream) => {
                if let Some(tx) = first.take() {
                    let _ = tx.send(None);
                }
                said = None;
                match stream.pump(&source, &ring, &stop) {
                    Ok(()) => {}
                    Err(e) => debug(format!("audio stream ended ({e}); opening it again")),
                }
            }
            Err(e) => {
                let message = explain(&source, &e);
                if said.as_ref() != Some(&message) {
                    eprintln!("recap: {message}");
                    said = Some(message.clone());
                }
                if let Some(tx) = first.take() {
                    let _ = tx.send(Some(message));
                }
                sleep_unless(&stop, RECHECK);
            }
        }
    }
    drop(devices);
    if com {
        // SAFETY: pairs the CoInitializeEx above; our COM objects are gone by now.
        unsafe { CoUninitialize() };
    }
}

fn explain(source: &Source, e: &windows::core::Error) -> String {
    match source {
        Source::Mic(_) if e.code() == E_ACCESSDENIED => {
            "Windows does not let Recap use the microphone (Settings › Privacy & security › \
             Microphone): recording silence"
                .into()
        }
        Source::Mic(Some(_)) => {
            format!("The chosen microphone is not there ({e}): recording silence")
        }
        Source::Mic(None) => format!("No microphone to record ({e}): recording silence"),
        Source::System => format!("System audio cannot be recorded ({e}): recording silence"),
    }
}

fn debug(message: String) {
    if std::env::var_os("RECAP_DEBUG").is_some() {
        eprintln!("recap: {message}");
    }
}

/// Wait `total`, or less if `stop` is set (Capture's drop wakes the thread).
fn sleep_unless(stop: &AtomicBool, total: Duration) {
    let end = Instant::now() + total;
    while !stop.load(Ordering::Relaxed) {
        let left = end.saturating_duration_since(Instant::now());
        if left.is_zero() {
            break;
        }
        std::thread::park_timeout(left);
    }
}

/// An open, started WASAPI stream.
struct Stream {
    client: IAudioClient,
    capture: IAudioCaptureClient,
    /// The endpoint, to notice when the default moves to another one.
    id: Option<String>,
    devices: IMMDeviceEnumerator,
}

impl Stream {
    fn open(devices: &IMMDeviceEnumerator, source: &Source) -> windows::core::Result<Self> {
        // SAFETY: COM calls on objects the `windows` crate owns and releases; `format`
        // outlives Initialize, which copies it.
        unsafe {
            let device = device(devices, source)?;
            let client: IAudioClient = device.Activate(CLSCTX_ALL, None)?;
            let block = (CHANNELS * 4) as u16;
            let format = WAVEFORMATEX {
                wFormatTag: FLOAT,
                nChannels: CHANNELS as u16,
                nSamplesPerSec: RATE,
                nAvgBytesPerSec: RATE * u32::from(block),
                nBlockAlign: block,
                wBitsPerSample: 32,
                cbSize: 0,
            };
            let mut flags =
                AUDCLNT_STREAMFLAGS_AUTOCONVERTPCM | AUDCLNT_STREAMFLAGS_SRC_DEFAULT_QUALITY;
            if matches!(source, Source::System) {
                flags |= AUDCLNT_STREAMFLAGS_LOOPBACK;
            }
            client.Initialize(AUDCLNT_SHAREMODE_SHARED, flags, BUFFER, 0, &format, None)?;
            let capture: IAudioCaptureClient = client.GetService()?;
            client.Start()?;
            Ok(Self {
                client,
                capture,
                id: endpoint_id(&device),
                devices: devices.clone(),
            })
        }
    }

    /// Move samples into `ring` until `stop` (`Ok`) or the stream ends (`Err`).
    fn pump(&self, source: &Source, ring: &Ring, stop: &AtomicBool) -> windows::core::Result<()> {
        let follows_default = !matches!(source, Source::Mic(Some(_)));
        let mut checked = Instant::now();
        let result = loop {
            if stop.load(Ordering::Relaxed) {
                break Ok(());
            }
            std::thread::sleep(POLL);
            if let Err(e) = self.drain(ring) {
                break Err(e);
            }
            if follows_default && checked.elapsed() >= RECHECK {
                checked = Instant::now();
                // SAFETY: plain COM calls.
                let now = unsafe { device(&self.devices, source) }
                    .ok()
                    .and_then(|d| endpoint_id(&d));
                if now.is_some() && now != self.id {
                    break Err(windows::core::Error::new(
                        windows::core::HRESULT(0),
                        "the default device changed",
                    ));
                }
            }
        };
        // SAFETY: stopping our own client.
        unsafe {
            let _ = self.client.Stop();
        }
        result
    }

    /// Everything Windows has buffered, into `ring`.
    fn drain(&self, ring: &Ring) -> windows::core::Result<()> {
        // SAFETY: each buffer is read within the frames Windows reports, then released.
        unsafe {
            while self.capture.GetNextPacketSize()? > 0 {
                let mut data = std::ptr::null_mut();
                let mut frames = 0u32;
                let mut flags = 0u32;
                self.capture
                    .GetBuffer(&mut data, &mut frames, &mut flags, None, None)?;
                let n = frames as usize * CHANNELS as usize;
                if flags & AUDCLNT_BUFFERFLAGS_SILENT.0 as u32 != 0 || data.is_null() {
                    ring.push_silence(n);
                } else {
                    ring.push(std::slice::from_raw_parts(data as *const f32, n));
                }
                self.capture.ReleaseBuffer(frames)?;
            }
        }
        Ok(())
    }
}

/// The endpoint `source` means now.
unsafe fn device(
    devices: &IMMDeviceEnumerator,
    source: &Source,
) -> windows::core::Result<IMMDevice> {
    // SAFETY: plain COM calls.
    unsafe {
        match source {
            Source::System => devices.GetDefaultAudioEndpoint(eRender, eConsole),
            Source::Mic(None) => devices.GetDefaultAudioEndpoint(eCapture, eConsole),
            Source::Mic(Some(id)) => devices.GetDevice(&HSTRING::from(id.as_str())),
        }
    }
}

fn endpoint_id(device: &IMMDevice) -> Option<String> {
    // SAFETY: the id string is Windows' copy, freed after reading.
    unsafe {
        let id = device.GetId().ok()?;
        let text = id.to_string().ok();
        CoTaskMemFree(Some(id.0 as *const _));
        text
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// Plays a quiet tone for a second and records it back, so it is ignored by default:
    /// `cargo test -p recap-media wasapi_live -- --ignored --nocapture`. Needs speakers (even
    /// virtual ones), a microphone and `ffmpeg` on `PATH`.
    #[test]
    #[ignore = "plays a sound on the real speakers"]
    fn wasapi_live() {
        let dir = tempfile::tempdir().unwrap();
        let wav = dir.path().join("tone.wav");
        let made = std::process::Command::new("ffmpeg")
            .args(["-v", "error", "-y", "-f", "lavfi", "-i"])
            .arg("sine=frequency=440:duration=1,volume=0.2")
            .arg(&wav)
            .status()
            .unwrap();
        assert!(made.success());

        let system = Ring::new();
        let mic = Ring::new();
        let capture = start(Some(system.clone()), Some(mic.clone()), None).unwrap();
        assert_eq!(capture.problem(), None);
        let play = std::process::Command::new("powershell")
            .args(["-NoProfile", "-Command"])
            .arg(format!(
                "(New-Object Media.SoundPlayer '{}').PlaySync()",
                wav.display()
            ))
            .spawn()
            .unwrap();
        let (mut heard, mut loudest, mut from_mic) = (0, 0f32, 0);
        let end = Instant::now() + Duration::from_secs(4);
        while Instant::now() < end {
            std::thread::sleep(Duration::from_millis(100));
            let s = system.take(usize::MAX);
            heard += s.len();
            loudest = s.iter().fold(loudest, |m, x| m.max(x.abs()));
            from_mic += mic.take(usize::MAX).len();
        }
        let mut play = play;
        play.wait().unwrap();
        drop(capture);
        eprintln!("system: {heard} samples, peak {loudest:.3}; microphone: {from_mic} samples");
        // After Windows' volume, so not as loud as it was played.
        assert!(loudest > 0.005, "the tone came back through loopback");
        assert!(heard >= RATE as usize * CHANNELS as usize / 2);
        assert!(
            from_mic >= RATE as usize * CHANNELS as usize,
            "the microphone delivers"
        );

        // A microphone that is not there: silence, and a reason.
        let missing = start(
            None,
            Some(Ring::new()),
            Some("{0.0.1.00000000}.{nope}".into()),
        )
        .unwrap();
        let problem = missing.problem().unwrap();
        eprintln!("{problem}");
        assert!(problem.starts_with("The chosen microphone"));
    }
}
