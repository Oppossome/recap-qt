//! System audio and microphone capture through PipeWire: two capture streams, which PipeWire
//! converts to the rings' format.

use std::sync::Arc;

use pipewire as pw;
use pw::spa;

use super::{CHANNELS, RATE, Ring};

/// A running capture. Dropping it stops capturing.
pub struct Capture {
    stop: pw::channel::Sender<()>,
    thread: Option<std::thread::JoinHandle<()>>,
}

impl Capture {
    /// Why a source records silence, for the user. PipeWire streams wait for their node
    /// instead, so there is nothing to say.
    pub fn problem(&self) -> Option<String> {
        None
    }
}

pub fn start(
    system: Option<Arc<Ring>>,
    mic: Option<Arc<Ring>>,
    mic_device: Option<String>,
) -> Option<Capture> {
    let (stop, rx) = pw::channel::channel::<()>();
    let thread = std::thread::Builder::new()
        .name("recap-audio".into())
        .spawn(move || {
            if let Err(e) = run(system, mic, mic_device, rx) {
                eprintln!("recap: audio capture unavailable ({e}); recording silence");
            }
        });
    match thread {
        Ok(t) => Some(Capture {
            stop,
            thread: Some(t),
        }),
        Err(e) => {
            eprintln!("recap: audio capture thread: {e}");
            None
        }
    }
}

impl Drop for Capture {
    fn drop(&mut self) {
        let _ = self.stop.send(());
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
