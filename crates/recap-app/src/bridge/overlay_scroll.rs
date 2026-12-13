//! The `Overlay` bridge's scrolling capture (FEATURES › 09): the screencast, the stitching
//! thread ([`ScrollWorker`]) and what Done, Copy, Save and Open in editor do with the image.
//! The overlay state itself is [`ScrollSession`](crate::scrolling::ScrollSession).

use crate::bridge::Say;
use crate::bridge::set;
use std::pin::Pin;
use std::sync::Arc;
use std::time::Duration;

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::QString;
use recap_capture::CaptureError;
use recap_capture::screencast::{CastOptions, Crop};
use recap_core::Frame;
use recap_stitch::Status;

use super::{edit, export, qobject};
use crate::captures::Toast;
use crate::context;
use crate::controller;
use crate::scroll_worker::{Cmd, Event, Finish, ScrollWorker, Update};
use crate::scrolling::{Released, ScrollPhase};

const GAP_NOTE: &str = "The part after the gap was left out";
const NOT_MOVING: &str = "Nothing scrolls there — pick an area inside a scrollable window";

fn phase() -> Option<ScrollPhase> {
    controller::with(|c| c.scroll().map(|s| s.phase))
}

impl qobject::Overlay {
    /// Scrolling capture was chosen (or carried over from the capture tool): ask for the
    /// live screens, without the pointer and with scroll input for Auto-scroll.
    pub(super) fn start_scroll_cast(self: Pin<&mut Self>) {
        self.open_cast(
            CastOptions::SCROLL,
            || phase() == Some(ScrollPhase::Starting),
            |mut o, sizes| {
                let can_auto = o.cast.as_ref().is_some_and(|c| c.auto_scroll().is_some());
                controller::with(|c| c.scroll_cast_ready(sizes, can_auto));
                if phase() == Some(ScrollPhase::Capturing) {
                    o.as_mut().begin_stitching();
                    o.as_mut().say(Toast::info(
                        "Screens unfrozen — scroll the page to capture more",
                        "scroll",
                    ));
                }
                o.sync();
            },
            |e| {
                controller::with(|c| c.scroll_failed());
                match e {
                    CaptureError::Denied => "Scrolling capture was not allowed".to_owned(),
                    CaptureError::Unsupported => "This desktop cannot share the screen".to_owned(),
                    e => format!("Could not start scrolling capture: {e}"),
                }
            },
        );
    }

    pub(super) fn scroll_from_tool(mut self: Pin<&mut Self>) {
        if controller::with(|c| c.scroll_from_tool()) {
            self.as_mut().sync();
            self.start_scroll_cast();
        }
    }

    /// A release while choosing the area.
    pub(super) fn scroll_released(mut self: Pin<&mut Self>, released: Released) {
        match released {
            Released::Chosen => self.as_mut().begin_stitching(),
            Released::NoWindow => self.as_mut().say(Toast::info(NOT_MOVING, "warn")),
            Released::Nothing => {}
        }
    }

    /// The area is chosen: crop the cast to it and start the stitching thread.
    fn begin_stitching(mut self: Pin<&mut Self>) {
        let region = controller::with(|c| c.scroll().and_then(|s| s.region));
        let (Some((screen, rect)), Some(cast)) = (region, self.cast.clone()) else {
            return;
        };
        cast.set_crop(Some(Crop { screen, rect }));
        let generation = self.stitch_gen.wrapping_add(1);
        let thread = self.qt_thread();
        let worker = ScrollWorker::start(cast, screen, rect, move |update| {
            let _ = thread.queue(move |o| o.scroll_update(generation, update));
        });
        let mut r = self.as_mut().rust_mut();
        r.stitch_gen = generation;
        r.stitching = Some(worker);
    }

    /// Stop stitching, or recording's area (Esc, Cancel): the area is chosen again on the
    /// whole screens.
    pub(super) fn stop_stitching(mut self: Pin<&mut Self>) {
        let mut r = self.as_mut().rust_mut();
        r.stitching = None;
        r.stitch_gen = r.stitch_gen.wrapping_add(1);
        if let Some(cast) = &self.cast {
            cast.set_crop(None);
        }
    }

    fn scroll_update(mut self: Pin<&mut Self>, generation: u32, update: Update) {
        if generation != self.stitch_gen
            || !matches!(
                phase(),
                Some(ScrollPhase::Capturing | ScrollPhase::Finishing)
            )
        {
            return;
        }
        match update {
            Update::Progress { status, preview } => {
                let (w, h) = (preview.width() as i32, preview.height() as i32);
                controller::with(|c| {
                    if let Some(s) = c.scroll_mut() {
                        s.status = Some(status);
                        s.preview = Some(Arc::new(preview));
                    }
                });
                set!(self, scroll_preview_width, w, scroll_preview_width_changed);
                set!(
                    self,
                    scroll_preview_height,
                    h,
                    scroll_preview_height_changed
                );
                let rev = self.scroll_preview_rev.wrapping_add(1);
                set!(self, scroll_preview_rev, rev, scroll_preview_rev_changed);
                return self.sync_scroll();
            }
            Update::Event(event) => {
                controller::with(|c| {
                    if let Some(s) = c.scroll_mut() {
                        match event {
                            Event::AutoEnded => {
                                s.auto = false;
                                s.ended = true;
                            }
                            Event::AutoStopped | Event::Limit => s.auto = false,
                            Event::NotMoving => {}
                        }
                    }
                });
                match event {
                    Event::AutoEnded => self
                        .as_mut()
                        .say(Toast::ok("Reached the end of the page", "check")),
                    Event::Limit => self
                        .as_mut()
                        .say(Toast::info("Reached the 20,000 px limit", "info")),
                    Event::NotMoving => self.as_mut().say(Toast::info(NOT_MOVING, "warn")),
                    Event::AutoStopped => {}
                }
            }
            Update::Finished(then, result) => {
                self.as_mut().rust_mut().stitching = None;
                let Some((frame, status)) = result else {
                    controller::with(|c| c.scroll_mut().map(|s| s.reselect()));
                    self.as_mut().stop_stitching();
                    self.as_mut()
                        .error("Nothing was captured: no frames arrived");
                    return self.sync();
                };
                return self.scroll_finished(then, frame, status);
            }
        }
        self.sync();
    }

    pub(super) fn scroll_toggle_auto(self: Pin<&mut Self>) {
        let on = controller::with(|c| {
            let s = c.scroll_mut()?;
            if s.phase != ScrollPhase::Capturing || !s.can_auto {
                return None;
            }
            s.auto = !s.auto;
            s.ended = false;
            Some(s.auto)
        });
        let (Some(on), Some(worker)) = (on, &self.stitching) else {
            return;
        };
        worker.send(Cmd::Auto(on));
        self.sync();
    }

    pub(super) fn scroll_restart(mut self: Pin<&mut Self>) {
        let capturing = controller::with(|c| {
            let s = c.scroll_mut()?;
            (s.phase == ScrollPhase::Capturing).then(|| {
                s.auto = false;
                s.ended = false;
            })
        });
        let (Some(()), Some(worker)) = (capturing, &self.stitching) else {
            return;
        };
        worker.send(Cmd::Restart);
        self.as_mut()
            .say(Toast::ok("Started over from this point", "restart"));
        self.sync();
    }

    /// Done, Copy, Save, Open in editor: ask the stitcher for the image;
    /// [`Self::scroll_finished`] gets it.
    pub(super) fn finish_scroll(self: Pin<&mut Self>, then: Finish) {
        let Some(worker) = &self.stitching else {
            return;
        };
        let capturing = controller::with(|c| {
            let s = c.scroll_mut()?;
            (s.phase == ScrollPhase::Capturing).then(|| {
                s.phase = ScrollPhase::Finishing;
                s.auto = false;
            })
        });
        if capturing.is_some() {
            worker.send(Cmd::Finish(then));
            self.sync();
        }
    }

    /// The image is ready: hand it on like a screenshot (FEATURES › 09 › Toolbar).
    fn scroll_finished(mut self: Pin<&mut Self>, then: Finish, frame: Frame, status: Status) {
        let screen = controller::with(|c| {
            c.scroll()
                .and_then(|s| s.region)
                .map_or(c.menu_screen(), |(s, _)| s)
        });
        let gap = status.gaps > 0;
        if gap {
            println!("{GAP_NOTE}");
        }
        match then {
            Finish::Editor => edit(frame),
            Finish::Export { copy, save } => {
                if let Err(t) = export(frame, copy, save, screen, gap.then_some(GAP_NOTE)) {
                    // Back to capturing is not possible (the stitcher ended): choose the
                    // area again.
                    controller::with(|c| c.scroll_mut().map(|s| s.reselect()));
                    self.as_mut().stop_stitching();
                    self.as_mut().sync();
                    return self.say(t);
                }
            }
        }
        self.close();
    }

    /// `Esc` once capturing began: back to the Capture menu on screens frozen again, once
    /// the overlay is off them.
    pub(super) fn refreeze(mut self: Pin<&mut Self>) {
        self.as_mut().end_cast();
        self.as_mut().sync();
        let thread = self.qt_thread();
        context::get().runtime.spawn(async move {
            tokio::time::sleep(Duration::from_millis(200)).await;
            let _ = thread.queue(|o| o.start(QString::default()));
        });
    }

    /// Copy the scrolling capture's state into the properties.
    pub(super) fn sync_scroll(mut self: Pin<&mut Self>) {
        #[derive(Default)]
        struct View {
            phase: &'static str,
            width: i32,
            height: i32,
            header: f64,
            moved: bool,
            gap: bool,
            auto: bool,
            can_auto: bool,
            ended: bool,
            limited: bool,
        }
        let v = controller::with(|c| {
            let s = c.scroll()?;
            let region = s.region;
            let scale = region.map_or(1.0, |(i, _)| c.live_scale(i));
            let status = s.status.as_ref();
            let size = status
                .map(|st| st.size)
                .or(region.map(|(_, r)| r.size()))
                .unwrap_or_default();
            Some(View {
                phase: s.phase.id(),
                width: size.width as i32,
                height: size.height as i32,
                header: status.map_or(0.0, |st| st.header as f64 / scale),
                moved: status.is_some_and(|st| st.moved),
                gap: status.is_some_and(|st| st.gaps > 0),
                auto: s.auto,
                can_auto: s.can_auto,
                ended: s.ended,
                limited: status.is_some_and(|st| st.limited),
            })
        })
        .unwrap_or_default();
        set!(self, scroll_width, v.width, scroll_width_changed);
        set!(self, scroll_height, v.height, scroll_height_changed);
        set!(self, scroll_header, v.header, scroll_header_changed);
        set!(self, scroll_moved, v.moved, scroll_moved_changed);
        set!(self, scroll_gap, v.gap, scroll_gap_changed);
        set!(self, scroll_auto, v.auto, scroll_auto_changed);
        set!(self, scroll_can_auto, v.can_auto, scroll_can_auto_changed);
        set!(self, scroll_ended, v.ended, scroll_ended_changed);
        set!(self, scroll_limited, v.limited, scroll_limited_changed);
        // Last: QML reacts to the phase with the rest in place.
        set!(
            self,
            scroll_phase,
            QString::from(v.phase),
            scroll_phase_changed
        );
    }
}
