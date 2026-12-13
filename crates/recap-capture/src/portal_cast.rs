//! Screencast through `org.freedesktop.portal.ScreenCast` and PipeWire (KDE, GNOME,
//! Hyprland…).
//!
//! The portal asks the user which screens to share the first time; the answer is kept as a
//! restore token so later recordings start without asking. Each shared screen is a PipeWire
//! stream, read on a thread of its own; the cursor is drawn into the frames, except for
//! scrolling capture.
//!
//! Scrolling capture also asks for the pointer, for Auto-scroll: the cast then runs inside a
//! RemoteDesktop session, so one dialog covers both. Where that portal is missing (the
//! wlroots portals) the cast is a plain one and Auto-scroll is not offered.

use std::os::fd::OwnedFd;
use std::path::PathBuf;
use std::sync::Arc;

use ashpd::desktop::remote_desktop::{Axis, DeviceType, RemoteDesktop};
use ashpd::desktop::screencast::{CursorMode, Screencast as Portal, SourceType, Stream};
use ashpd::desktop::{PersistMode, ResponseError, Session};
use pipewire as pw;
use pw::spa;
use recap_core::{PxPoint, PxSize};

use crate::screencast::{
    AutoScroll, CastOptions, Crop, CropSink, PixelFormat, Screencast, VideoFrame,
};
use crate::{CaptureError, ScreenLayout};

/// Where the portal's restore token is kept.
fn token_path() -> PathBuf {
    recap_core::naming::data_dir().join("screencast-token")
}

/// The same for casts that come with the pointer (scrolling capture).
fn remote_token_path() -> PathBuf {
    recap_core::naming::data_dir().join("remote-desktop-token")
}

fn keep_token(path: PathBuf, token: Option<&str>) {
    if let Some(t) = token
        && let Err(e) = recap_core::fsutil::write_atomic(&path, t.as_bytes())
    {
        eprintln!("recap: could not keep the screencast permission: {e}");
    }
}

fn portal_error(e: ashpd::Error) -> CaptureError {
    match e {
        ashpd::Error::Response(ResponseError::Cancelled) => CaptureError::Denied,
        e => CaptureError::Portal(e.to_string()),
    }
}

/// The pointer cursor mode for `options`: hidden when asked and offered.
async fn cursor_mode(proxy: &Portal, options: CastOptions) -> CursorMode {
    if !options.hide_cursor {
        return CursorMode::EMBEDDED;
    }
    match proxy.available_cursor_modes().await {
        Ok(modes) if modes.contains(CursorMode::HIDDEN) => CursorMode::HIDDEN,
        _ => CursorMode::EMBEDDED,
    }
}

/// A running portal screencast.
pub struct PortalCast {
    sink: Arc<CropSink>,
    stop: Option<pw::channel::Sender<()>>,
    thread: Option<std::thread::JoinHandle<()>>,
    /// A plain cast's session; a cast with the pointer keeps its session in `input`.
    session: Option<Session<Portal>>,
    input: Option<Arc<RemoteInput>>,
    runtime: tokio::runtime::Handle,
}

impl Screencast for PortalCast {
    fn sizes(&self) -> Vec<Option<PxSize>> {
        self.sink.sizes()
    }
    fn set_crop(&self, crop: Option<Crop>) {
        self.sink.set_crop(crop);
    }
    fn latest(&self) -> Option<Arc<VideoFrame>> {
        self.sink.latest()
    }
    fn auto_scroll(&self) -> Option<Arc<dyn AutoScroll>> {
        self.input.clone().map(|i| i as Arc<dyn AutoScroll>)
    }
}

/// The pointer of a RemoteDesktop session: Auto-scroll on Wayland.
struct RemoteInput {
    proxy: RemoteDesktop,
    /// Closed when the last user lets go.
    session: Option<Session<RemoteDesktop>>,
    /// Per screen: the PipeWire node showing it and that stream's logical size.
    streams: Vec<Option<(u32, (i32, i32))>>,
    sink: Arc<CropSink>,
    runtime: tokio::runtime::Handle,
}

impl AutoScroll for RemoteInput {
    fn scroll(&self, screen: usize, at: PxPoint, steps: i32) -> Result<(), CaptureError> {
        let (Some(Some((node, logical))), Some(Some(size)), Some(session)) = (
            self.streams.get(screen).copied(),
            self.sink.sizes().get(screen).copied(),
            self.session.as_ref(),
        ) else {
            return Ok(());
        };
        // The portal places the pointer in the stream's logical pixels.
        let x = at.x as f64 * logical.0 as f64 / size.width.max(1) as f64;
        let y = at.y as f64 * logical.1 as f64 / size.height.max(1) as f64;
        self.runtime
            .block_on(async {
                self.proxy
                    .notify_pointer_motion_absolute(session, node, x, y, Default::default())
                    .await?;
                self.proxy
                    .notify_pointer_axis_discrete(
                        session,
                        Axis::Vertical,
                        steps,
                        Default::default(),
                    )
                    .await
            })
            .map_err(portal_error)
    }
}

impl Drop for RemoteInput {
    fn drop(&mut self) {
        if let Some(session) = self.session.take() {
            // Possibly on a runtime thread, where blocking is not allowed.
            self.runtime.spawn(async move {
                let _ = session.close().await;
            });
        }
    }
}

impl Drop for PortalCast {
    fn drop(&mut self) {
        if let Some(tx) = self.stop.take() {
            let _ = tx.send(());
        }
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
        if let Some(session) = self.session.take() {
            let _ = self.runtime.block_on(session.close());
        }
    }
}

/// Which of `screens` a portal stream shows: by position, else by size, else in order.
fn match_streams(streams: &[Stream], screens: &[ScreenLayout]) -> Vec<(usize, u32)> {
    let mut used = vec![false; screens.len()];
    let mut out = Vec::new();
    for s in streams {
        let by_pos = s.position().and_then(|(x, y)| {
            screens
                .iter()
                .position(|sc| sc.logical.x == x && sc.logical.y == y)
        });
        let by_size = || {
            s.size().and_then(|(w, h)| {
                screens.iter().enumerate().position(|(i, sc)| {
                    !used[i]
                        && ((sc.logical.width as i32 == w && sc.logical.height as i32 == h)
                            || (sc.scale.to_device(sc.logical.width as f64) == w
                                && sc.scale.to_device(sc.logical.height as f64) == h))
                })
            })
        };
        let first_free = || used.iter().position(|u| !u);
        if let Some(i) = by_pos.or_else(by_size).or_else(first_free)
            && !used[i]
        {
            used[i] = true;
            out.push((i, s.pipe_wire_node_id()));
        }
    }
    out
}

async fn start_portal(
    options: CastOptions,
) -> Result<(Session<Portal>, Vec<Stream>, OwnedFd), CaptureError> {
    let proxy = Portal::new().await.map_err(portal_error)?;
    let session = proxy
        .create_session(Default::default())
        .await
        .map_err(portal_error)?;
    let token = std::fs::read_to_string(token_path()).ok();
    let options = ashpd::desktop::screencast::SelectSourcesOptions::default()
        .set_cursor_mode(cursor_mode(&proxy, options).await)
        .set_sources(SourceType::MONITOR)
        .set_multiple(true)
        .set_persist_mode(PersistMode::ExplicitlyRevoked)
        .set_restore_token(token.as_deref().map(str::trim));
    proxy
        .select_sources(&session, options)
        .await
        .and_then(|r| r.response())
        .map_err(portal_error)?;
    let streams = proxy
        .start(&session, None, Default::default())
        .await
        .and_then(|r| r.response())
        .map_err(portal_error)?;
    keep_token(token_path(), streams.restore_token());
    let fd = proxy
        .open_pipe_wire_remote(&session, Default::default())
        .await
        .map_err(portal_error)?;
    Ok((session, streams.streams().to_vec(), fd))
}

/// A cast inside a RemoteDesktop session, with the pointer. `Ok(None)` where the desktop
/// has no such portal or it cannot move the pointer: then a plain cast is used.
async fn start_remote(
    options: CastOptions,
) -> Result<Option<(RemoteDesktop, Session<RemoteDesktop>, Vec<Stream>, OwnedFd)>, CaptureError> {
    let Ok(remote) = RemoteDesktop::new().await else {
        return Ok(None);
    };
    match remote.available_device_types().await {
        Ok(types) if types.contains(DeviceType::POINTER) => {}
        _ => return Ok(None),
    }
    let cast = Portal::new().await.map_err(portal_error)?;
    let session = remote
        .create_session(Default::default())
        .await
        .map_err(portal_error)?;
    let mut devices = ashpd::desktop::remote_desktop::SelectDevicesOptions::default()
        .set_devices(DeviceType::POINTER);
    // Restoring a remote session needs version 2; older portals ask each time.
    let token = std::fs::read_to_string(remote_token_path()).ok();
    if remote.version() >= 2 {
        devices = devices
            .set_persist_mode(PersistMode::ExplicitlyRevoked)
            .set_restore_token(token.as_deref().map(str::trim));
    }
    remote
        .select_devices(&session, devices)
        .await
        .and_then(|r| r.response())
        .map_err(portal_error)?;
    let sources = ashpd::desktop::screencast::SelectSourcesOptions::default()
        .set_cursor_mode(cursor_mode(&cast, options).await)
        .set_sources(SourceType::MONITOR)
        .set_multiple(true);
    cast.select_sources(&session, sources)
        .await
        .and_then(|r| r.response())
        .map_err(portal_error)?;
    let selected = remote
        .start(&session, None, Default::default())
        .await
        .and_then(|r| r.response())
        .map_err(portal_error)?;
    keep_token(remote_token_path(), selected.restore_token());
    let streams = selected.streams().to_vec();
    let fd = cast
        .open_pipe_wire_remote(&session, Default::default())
        .await
        .map_err(portal_error)?;
    if !selected.devices().contains(DeviceType::POINTER) {
        eprintln!("recap: the desktop did not allow the pointer: no Auto-scroll");
    }
    Ok(Some((remote, session, streams, fd)))
}

/// Ask the portal for the screens (may show its dialog) and start reading them.
pub fn start(
    runtime: &tokio::runtime::Handle,
    screens: &[ScreenLayout],
    options: CastOptions,
) -> Result<Box<dyn Screencast>, CaptureError> {
    let remote = if options.scroll_input {
        runtime.block_on(start_remote(options))?
    } else {
        None
    };
    let (session, remote, streams, fd) = match remote {
        Some((proxy, session, streams, fd)) => (None, Some((proxy, session)), streams, fd),
        None => {
            let (session, streams, fd) = runtime.block_on(start_portal(options))?;
            (Some(session), None, streams, fd)
        }
    };
    let targets = match_streams(&streams, screens);
    if targets.is_empty() {
        return Err(CaptureError::Denied);
    }
    let sink = CropSink::new(screens.len());
    let (tx, rx) = pw::channel::channel::<()>();
    let thread_sink = sink.clone();
    let thread_targets = targets.clone();
    let (ready_tx, ready_rx) = std::sync::mpsc::channel::<Result<(), String>>();
    let thread = std::thread::Builder::new()
        .name("recap-screencast".into())
        .spawn(move || {
            if let Err(e) = run(fd, thread_targets, thread_sink, rx, &ready_tx) {
                let _ = ready_tx.send(Err(e.to_string()));
            }
        })
        .map_err(CaptureError::Io)?;
    match ready_rx.recv() {
        Ok(Ok(())) => {}
        Ok(Err(e)) => return Err(CaptureError::Portal(format!("PipeWire: {e}"))),
        Err(_) => return Err(CaptureError::Portal("PipeWire thread ended".into())),
    }
    let input = remote.map(|(proxy, session)| {
        let mut per_screen = vec![None; screens.len()];
        for &(screen, node) in &targets {
            let size = streams
                .iter()
                .find(|s| s.pipe_wire_node_id() == node)
                .and_then(Stream::size);
            per_screen[screen] = size.map(|s| (node, s));
        }
        Arc::new(RemoteInput {
            proxy,
            session: Some(session),
            streams: per_screen,
            sink: sink.clone(),
            runtime: runtime.clone(),
        })
    });
    Ok(Box::new(PortalCast {
        sink,
        stop: Some(tx),
        thread: Some(thread),
        session,
        input,
        runtime: runtime.clone(),
    }))
}

struct StreamData {
    screen: usize,
    sink: Arc<CropSink>,
    info: spa::param::video::VideoInfoRaw,
    format: Option<PixelFormat>,
}

fn pixel_format(f: spa::param::video::VideoFormat) -> Option<PixelFormat> {
    use spa::param::video::VideoFormat as F;
    match f {
        F::BGRx => Some(PixelFormat::Bgrx),
        F::BGRA => Some(PixelFormat::Bgra),
        F::RGBx => Some(PixelFormat::Rgbx),
        F::RGBA => Some(PixelFormat::Rgba),
        _ => None,
    }
}

/// The formats we take: 4-byte RGB in shared memory (no DMA-BUF modifiers, so the
/// compositor hands us mappable buffers).
fn format_params() -> Vec<u8> {
    use spa::param::format::{FormatProperties, MediaSubtype, MediaType};
    use spa::param::video::VideoFormat;
    let obj = spa::pod::object!(
        spa::utils::SpaTypes::ObjectParamFormat,
        spa::param::ParamType::EnumFormat,
        spa::pod::property!(FormatProperties::MediaType, Id, MediaType::Video),
        spa::pod::property!(FormatProperties::MediaSubtype, Id, MediaSubtype::Raw),
        spa::pod::property!(
            FormatProperties::VideoFormat,
            Choice,
            Enum,
            Id,
            VideoFormat::BGRx,
            VideoFormat::BGRx,
            VideoFormat::BGRA,
            VideoFormat::RGBx,
            VideoFormat::RGBA
        ),
        spa::pod::property!(
            FormatProperties::VideoSize,
            Choice,
            Range,
            Rectangle,
            spa::utils::Rectangle {
                width: 1920,
                height: 1080
            },
            spa::utils::Rectangle {
                width: 1,
                height: 1
            },
            spa::utils::Rectangle {
                width: 16384,
                height: 16384
            }
        ),
        spa::pod::property!(
            FormatProperties::VideoFramerate,
            Choice,
            Range,
            Fraction,
            spa::utils::Fraction { num: 60, denom: 1 },
            spa::utils::Fraction { num: 0, denom: 1 },
            spa::utils::Fraction { num: 240, denom: 1 }
        ),
    );
    spa::pod::serialize::PodSerializer::serialize(
        std::io::Cursor::new(Vec::new()),
        &spa::pod::Value::Object(obj),
    )
    .expect("format pod")
    .0
    .into_inner()
}

fn run(
    fd: OwnedFd,
    targets: Vec<(usize, u32)>,
    sink: Arc<CropSink>,
    stop: pw::channel::Receiver<()>,
    ready: &std::sync::mpsc::Sender<Result<(), String>>,
) -> Result<(), pw::Error> {
    pw::init();
    let mainloop = pw::main_loop::MainLoopRc::new(None)?;
    let context = pw::context::ContextRc::new(&mainloop, None)?;
    let core = context.connect_fd_rc(fd, None)?;
    let _stop = stop.attach(mainloop.loop_(), {
        let mainloop = mainloop.clone();
        move |()| mainloop.quit()
    });

    let params_bytes = format_params();
    let mut keep = Vec::new();
    for (screen, node) in targets {
        let stream = pw::stream::StreamRc::new(
            core.clone(),
            "recap-screencast",
            pw::properties::properties! {
                *pw::keys::MEDIA_TYPE => "Video",
                *pw::keys::MEDIA_CATEGORY => "Capture",
                *pw::keys::MEDIA_ROLE => "Screen",
            },
        )?;
        let data = StreamData {
            screen,
            sink: sink.clone(),
            info: Default::default(),
            format: None,
        };
        let listener = stream
            .add_local_listener_with_user_data(data)
            .param_changed(|_, d, id, param| {
                let Some(param) = param else { return };
                if id != spa::param::ParamType::Format.as_raw() {
                    return;
                }
                if d.info.parse(param).is_err() {
                    return;
                }
                d.format = pixel_format(d.info.format());
                let s = d.info.size();
                d.sink.set_size(d.screen, PxSize::new(s.width, s.height));
            })
            .process(|stream, d| {
                let Some(mut buffer) = stream.dequeue_buffer() else {
                    return;
                };
                let Some(format) = d.format else { return };
                let datas = buffer.datas_mut();
                let Some(first) = datas.first_mut() else {
                    return;
                };
                let (offset, stride, size) = {
                    let c = first.chunk();
                    (c.offset() as usize, c.stride(), c.size() as usize)
                };
                let s = d.info.size();
                let frame_size = PxSize::new(s.width, s.height);
                let stride = if stride > 0 {
                    stride as usize
                } else {
                    s.width as usize * 4
                };
                if let Some(bytes) = first.data()
                    && size > 0
                    && offset + size <= bytes.len()
                {
                    d.sink.offer(
                        d.screen,
                        frame_size,
                        stride,
                        format,
                        &bytes[offset..offset + size],
                    );
                }
            })
            .register()?;
        let mut params = [spa::pod::Pod::from_bytes(&params_bytes).expect("format pod")];
        stream.connect(
            spa::utils::Direction::Input,
            Some(node),
            pw::stream::StreamFlags::AUTOCONNECT | pw::stream::StreamFlags::MAP_BUFFERS,
            &mut params,
        )?;
        keep.push((stream, listener));
    }
    let _ = ready.send(Ok(()));
    mainloop.run();
    for (stream, _) in &keep {
        let _ = stream.disconnect();
    }
    Ok(())
}
