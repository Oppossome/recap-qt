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
use super::gdi::{Canvas, Cursors};
use crate::screencast::{Crop, CropSink, PixelFormat, Screencast, VideoFrame};

/// How soon a lost session is tried again.
const RETRY: Duration = Duration::from_millis(250);

pub struct Win32Cast {
    sink: Arc<CropSink>,
    /// Each screen in device pixels of the desktop.
    screens: Vec<PxRect>,
    state: Mutex<State>,
}

#[derive(Default)]
struct State {
    duplication: Option<Duplication>,
    /// Desktop Duplication was refused at the start: GDI for the rest of the cast.
    gdi_only: bool,
    /// A session was open once: losing it is temporary.
    opened: bool,
    retry_at: Option<Instant>,
    canvas: Option<Canvas>,
    cursors: Cursors,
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
}

impl Win32Cast {
    /// `gdi_only`: skip Desktop Duplication.
    pub fn new(sink: Arc<CropSink>, screens: Vec<PxRect>, gdi_only: bool) -> Self {
        Self {
            sink,
            screens,
            state: Mutex::new(State {
                gdi_only,
                ..State::default()
            }),
        }
    }

    /// Read `global` (device pixels of the desktop), which is `local` on `monitor`, into the
    /// canvas. False: nothing new to offer, so the last frame repeats.
    fn read(state: &mut State, monitor: PxRect, local: PxRect, global: PxRect) -> bool {
        if !state.gdi_only {
            if state
                .duplication
                .as_ref()
                .is_none_or(|d| d.monitor != monitor)
            {
                if state.retry_at.is_some_and(|t| Instant::now() < t) {
                    return false;
                }
                state.duplication = None;
                match Duplication::open(monitor) {
                    Ok(d) => {
                        if !state.opened && std::env::var_os("RECAP_DEBUG").is_some() {
                            eprintln!("recap: recording with Desktop Duplication");
                        }
                        state.duplication = Some(d);
                        state.opened = true;
                        state.retry_at = None;
                    }
                    Err(e) if !state.opened => {
                        state.say(format!(
                            "Desktop Duplication is not available ({e}); reading the screen with GDI"
                        ));
                        state.gdi_only = true;
                    }
                    Err(e) => {
                        state.say(format!("the screen cannot be read for now ({e})"));
                        state.retry_at = Some(Instant::now() + RETRY);
                        return false;
                    }
                }
            }
            if let (Some(d), Some(canvas)) = (&mut state.duplication, &mut state.canvas) {
                match d.read(local, canvas.pixels_mut()) {
                    Ok(true) => return true,
                    // No desktop image yet: this frame comes from GDI.
                    Ok(false) => {}
                    Err(e) => {
                        state.say(format!("the screen cannot be read for now ({e})"));
                        state.duplication = None;
                        return false;
                    }
                }
            }
        }
        let Some(canvas) = &mut state.canvas else {
            return false;
        };
        match canvas.blit(global) {
            Ok(()) => true,
            Err(e) => {
                state.say(format!("could not read the screen: {e}"));
                false
            }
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
            match Canvas::new(global.width, global.height) {
                Ok(c) => state.canvas = Some(c),
                Err(e) => {
                    state.say(format!("could not read the screen: {e}"));
                    return self.sink.latest();
                }
            }
        }
        if Self::read(state, monitor, local, global)
            && let Some(canvas) = &mut state.canvas
        {
            canvas.draw_cursor(global, &mut state.cursors);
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
