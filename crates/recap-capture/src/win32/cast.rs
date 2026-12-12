//! Recording on Windows: like X11, each frame is read when the recorder asks for it, so
//! exactly as many are read as are written.
//!
//! Frames come from Desktop Duplication ([`dxgi`]). Where Windows refuses it from the start,
//! the cast reads each frame with GDI instead, slower but always there. When a session is
//! lost later (lock screen, UAC prompt, resolution change), the last frame repeats while it
//! is opened again. Either way Windows draws the pointer in ([`Canvas::draw_cursor`]).
//! `RECAP_WIN32_GDI=1` skips Desktop Duplication, to try the fallback.

use std::sync::{Arc, Mutex};
use std::time::{Duration, Instant};

use recap_core::sync::MutexExt;
use recap_core::{PxRect, PxSize};

use super::dxgi::Duplication;
use super::gdi::{self, Canvas, Cursors, Pointer};
use crate::screencast::{Crop, CropSink, PixelFormat, Screencast, VideoFrame};

/// How soon a lost session is tried again.
const RETRY: Duration = Duration::from_millis(250);

pub struct Win32Cast {
    sink: Arc<CropSink>,
    /// Each screen in device pixels of the desktop.
    screens: Vec<PxRect>,
    state: Mutex<State>,
}

/// Where frames come from.
enum Source {
    /// Desktop Duplication, not tried yet.
    Untried,
    /// Desktop Duplication, which worked once: losing the session is temporary. `None` while
    /// it is lost, opened again from `retry_at`.
    Dxgi {
        session: Option<Duplication>,
        retry_at: Option<Instant>,
    },
    /// GDI for the rest of the cast.
    Gdi,
}

struct State {
    source: Source,
    canvas: Option<Canvas>,
    cursors: Cursors,
    /// What the sink's newest frame shows, when it came from Desktop Duplication: the
    /// region and the pointer. If neither changed and no new image came, it is still right.
    shown: Option<(PxRect, Option<Pointer>)>,
    /// What was last said in the log, so it is said once.
    said: Option<String>,
}

impl State {
    fn say(&mut self, message: String) {
        if self.said.as_ref() != Some(&message) {
            eprintln!("recap: {message}");
            self.said = Some(message);
        }
    }

    /// Read `global` (device pixels of the desktop), which is `local` on `monitor`, into the
    /// canvas. False: nothing new to offer, so the newest frame (`have_frame`) repeats.
    fn read(
        &mut self,
        monitor: PxRect,
        local: PxRect,
        global: PxRect,
        pointer: Option<Pointer>,
        have_frame: bool,
    ) -> bool {
        if let Some(read) = self.duplicate(monitor, local, global, pointer, have_frame) {
            return read;
        }
        self.shown = None;
        let Some(canvas) = &mut self.canvas else {
            return false;
        };
        match canvas.blit(global) {
            Ok(()) => true,
            Err(e) => {
                self.say(format!("could not read the screen: {e}"));
                false
            }
        }
    }

    /// [`read`](Self::read) with Desktop Duplication; `None`: read this frame with GDI.
    fn duplicate(
        &mut self,
        monitor: PxRect,
        local: PxRect,
        global: PxRect,
        pointer: Option<Pointer>,
        have_frame: bool,
    ) -> Option<bool> {
        let open = match &self.source {
            Source::Gdi => return None,
            Source::Untried => true,
            Source::Dxgi { session, retry_at } => {
                if session.as_ref().is_some_and(|d| d.monitor == monitor) {
                    false
                } else if retry_at.is_some_and(|t| Instant::now() < t) {
                    return Some(false);
                } else {
                    true
                }
            }
        };
        if open {
            let first = matches!(self.source, Source::Untried);
            self.shown = None;
            // Close the old session before opening another.
            self.source = Source::Dxgi {
                session: None,
                retry_at: None,
            };
            match Duplication::open(monitor) {
                Ok(d) => {
                    if first && std::env::var_os("RECAP_DEBUG").is_some() {
                        eprintln!("recap: recording with Desktop Duplication");
                    }
                    self.source = Source::Dxgi {
                        session: Some(d),
                        retry_at: None,
                    };
                }
                Err(e) if first => {
                    self.say(format!(
                        "Desktop Duplication is not available ({e}); reading the screen with GDI"
                    ));
                    self.source = Source::Gdi;
                    return None;
                }
                Err(e) => {
                    self.say(format!("the screen cannot be read for now ({e})"));
                    self.source = Source::Dxgi {
                        session: None,
                        retry_at: Some(Instant::now() + RETRY),
                    };
                    return Some(false);
                }
            }
        }
        let Source::Dxgi {
            session: Some(d), ..
        } = &mut self.source
        else {
            return None;
        };
        let canvas = self.canvas.as_mut()?;
        let read = d.update().and_then(|fresh| {
            if !fresh && have_frame && self.shown == Some((global, pointer)) {
                return Ok(None);
            }
            d.read(local, canvas.pixels_mut()).map(Some)
        });
        match read {
            // Nothing changed.
            Ok(None) => Some(false),
            Ok(Some(true)) => {
                self.shown = Some((global, pointer));
                Some(true)
            }
            // No desktop image yet.
            Ok(Some(false)) => None,
            Err(e) => {
                self.say(format!("the screen cannot be read for now ({e})"));
                self.shown = None;
                self.source = Source::Dxgi {
                    session: None,
                    retry_at: None,
                };
                Some(false)
            }
        }
    }
}

impl Win32Cast {
    /// `gdi_only`: skip Desktop Duplication.
    pub fn new(sink: Arc<CropSink>, screens: Vec<PxRect>, gdi_only: bool) -> Self {
        Self {
            sink,
            screens,
            state: Mutex::new(State {
                source: if gdi_only {
                    Source::Gdi
                } else {
                    Source::Untried
                },
                canvas: None,
                cursors: Cursors::default(),
                shown: None,
                said: None,
            }),
        }
    }
}

impl Screencast for Win32Cast {
    fn sizes(&self) -> Vec<Option<PxSize>> {
        self.sink.sizes()
    }

    fn set_crop(&self, crop: Option<Crop>) {
        self.sink.set_crop(crop);
    }

    fn latest(&self) -> Option<Arc<VideoFrame>> {
        let Some(crop) = self.sink.crop() else {
            return self.sink.latest();
        };
        let Some(monitor) = self.screens.get(crop.screen).copied() else {
            return self.sink.latest();
        };
        let Some(global) = crop
            .rect
            .translated(monitor.x, monitor.y)
            .intersect(&monitor)
        else {
            return self.sink.latest();
        };
        let local = global.translated(-monitor.x, -monitor.y);
        let mut state = self.state.locked();
        let state = &mut *state;
        if state
            .canvas
            .as_ref()
            .is_none_or(|c| (c.width(), c.height()) != (global.width, global.height))
        {
            state.canvas = None;
            state.shown = None;
            match Canvas::new(global.width, global.height) {
                Ok(c) => state.canvas = Some(c),
                Err(e) => {
                    state.say(format!("could not read the screen: {e}"));
                    return self.sink.latest();
                }
            }
        }
        let pointer = gdi::pointer();
        let have_frame = self.sink.latest().is_some();
        if state.read(monitor, local, global, pointer, have_frame)
            && let Some(canvas) = &mut state.canvas
        {
            if let Some(p) = pointer {
                canvas.draw_cursor(global, p, &mut state.cursors);
            }
            self.sink.offer_at(
                crop.screen,
                local,
                global.width as usize * 4,
                PixelFormat::Bgrx,
                canvas.pixels(),
            );
        }
        self.sink.latest()
    }
}
