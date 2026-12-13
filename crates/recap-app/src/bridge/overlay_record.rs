//! The `Overlay` bridge's recording (FEATURES › 04): the screencast, the recorder and the
//! meters. The overlay state itself is [`RecordSession`](crate::recording::RecordSession).

use crate::bridge::set;
use std::pin::Pin;
use std::sync::Arc;

use cxx_qt::{CxxQtType, Threading};
use recap_capture::CaptureError;
use recap_capture::screencast::{CastOptions, Crop};
use recap_core::{Capture, naming};
use recap_media::{RecordConfig, Recorded, Recorder};

use super::qobject;
use crate::bridge::native::JobGuard;
use crate::bridge::qs;
use crate::captures::{self, Toast};
use crate::context;
use crate::controller;
use crate::recording::{RecPhase, RecordSession};

impl qobject::Overlay {
    /// Record was chosen: ask for the live screens (the portal may show its dialog; the
    /// overlay stays hidden meanwhile).
    pub(super) fn start_cast(self: Pin<&mut Self>) {
        self.open_cast(
            CastOptions::RECORD,
            || controller::with(|c| c.record().is_some_and(|r| r.phase == RecPhase::Starting)),
            |mut o, sizes| {
                controller::with(|c| c.record_cast_ready(sizes));
                o.as_mut().sync();
            },
            |e| {
                // Back to the menu (the screens are still frozen there).
                controller::with(|c| c.record_failed());
                match e {
                    CaptureError::Denied => "Recording was not allowed".to_owned(),
                    CaptureError::Unsupported => "This desktop cannot record the screen".to_owned(),
                    e => format!("Could not record: {e}"),
                }
            },
        );
    }

    /// An area was chosen: the countdown runs in QML, or recording starts now.
    pub(super) fn area_chosen(self: Pin<&mut Self>) {
        if !context::get().settings.get().recording.countdown {
            self.record_begin();
        }
    }

    pub(super) fn record_begin(mut self: Pin<&mut Self>) {
        let region = controller::with(|c| {
            c.record()
                .filter(|r| r.phase == RecPhase::Countdown)
                .and_then(|r| r.region)
        });
        let (Some((screen, rect)), Some(cast)) = (region, self.cast.clone()) else {
            return;
        };
        if self.rec_starting {
            return;
        }
        self.as_mut().rust_mut().rec_starting = true;
        cast.set_crop(Some(Crop { screen, rect }));

        let settings = context::get().settings.get();
        let path = naming::next_path(
            &settings.files.recordings_path(),
            &settings.files.recording_pattern,
            naming::now_local(),
            "mp4",
        );
        let config = RecordConfig {
            path,
            size: rect.size(),
            fps: settings.recording.fps,
            system_audio: settings.recording.system_audio,
            mic: settings.recording.microphone,
            mic_device: settings.recording.microphone_device.clone(),
            ffmpeg: recap_media::probe::ffmpeg(),
        };
        let source: recap_media::recorder::FrameSource = {
            let cast = cast.clone();
            Arc::new(move || cast.latest())
        };
        let thread = self.qt_thread();
        context::get().runtime.spawn_blocking(move || {
            let result = Recorder::start(config, source);
            let _ = thread.queue(move |mut o| {
                o.as_mut().rust_mut().rec_starting = false;
                let still_wanted = controller::with(|c| {
                    c.record().is_some_and(|r| r.phase == RecPhase::Countdown)
                });
                match result {
                    Ok(r) if still_wanted => {
                        let (sys, mic) = (r.config().system_audio, r.config().mic);
                        if let Some(problem) = r.audio_problem() {
                            o.as_mut().toast(qs(problem), qs("warn"), qs("error"));
                        }
                        o.as_mut().rust_mut().recorder = Some(r);
                        o.as_mut().rust_mut().rec_system = sys;
                        o.as_mut().rec_system_changed();
                        o.as_mut().rust_mut().rec_mic = mic;
                        o.as_mut().rec_mic_changed();
                        controller::with(|c| {
                            if let Some(r) = c.record_mut() {
                                r.phase = RecPhase::Live;
                            }
                        });
                    }
                    Ok(r) => r.discard(),
                    Err(e) => {
                        controller::with(|c| c.record_mut().map(RecordSession::reselect));
                        o.as_mut().error(&format!("Could not start recording: {e}"));
                    }
                }
                o.as_mut().record_tick();
                o.as_mut().sync();
            });
        });
    }

    pub(super) fn record_toggle_pause(mut self: Pin<&mut Self>) {
        let Some(r) = &self.recorder else { return };
        let paused = if r.is_paused() {
            r.resume();
            false
        } else {
            r.pause();
            true
        };
        controller::with(|c| {
            if let Some(r) = c.record_mut() {
                r.phase = if paused {
                    RecPhase::Paused
                } else {
                    RecPhase::Live
                };
            }
        });
        if paused {
            self.as_mut().toast(
                qs("Paused — press Space to resume"),
                qs("pause"),
                qs("info"),
            );
        }
        self.as_mut().record_tick();
        self.as_mut().sync();
    }

    pub(super) fn record_toggle_mic(mut self: Pin<&mut Self>) {
        let Some(r) = &self.recorder else { return };
        if !r.config().mic {
            return;
        }
        let muted = !r.mic_muted();
        r.set_mic_muted(muted);
        let (text, icon) = if muted {
            ("Microphone muted", "micOff")
        } else {
            ("Microphone live", "mic")
        };
        self.as_mut().toast(qs(text), qs(icon), qs("ok"));
        self.as_mut().record_tick();
    }

    pub(super) fn record_restart(mut self: Pin<&mut Self>) {
        let Some(mut r) = self.as_mut().rust_mut().recorder.take() else {
            return;
        };
        match r.restart() {
            Ok(()) => {
                self.as_mut().rust_mut().recorder = Some(r);
                controller::with(|c| {
                    if let Some(r) = c.record_mut() {
                        r.phase = RecPhase::Live;
                    }
                });
                self.as_mut()
                    .toast(qs("Restarted"), qs("restart"), qs("ok"));
            }
            Err(e) => {
                controller::with(|c| c.record_mut().map(RecordSession::reselect));
                self.as_mut().error(&format!("Could not restart: {e}"));
            }
        }
        self.as_mut().record_tick();
        self.as_mut().sync();
    }

    /// The recording is gone; choose an area again.
    pub(super) fn throw_away_recording(mut self: Pin<&mut Self>) {
        if let Some(r) = self.as_mut().rust_mut().recorder.take() {
            r.discard();
        }
        if let Some(cast) = &self.cast {
            cast.set_crop(None);
        }
        self.as_mut()
            .toast(qs("Recording discarded"), qs("trash"), qs("ok"));
    }

    pub(super) fn record_discard(mut self: Pin<&mut Self>) {
        let recording = controller::with(|c| c.record().is_some_and(|r| r.phase.is_recording()));
        if recording {
            controller::with(|c| c.record_mut().map(RecordSession::reselect));
            self.as_mut().throw_away_recording();
            self.as_mut().sync();
        }
    }

    pub(super) fn record_stop(mut self: Pin<&mut Self>) {
        let Some(r) = self.as_mut().rust_mut().recorder.take() else {
            return;
        };
        let screen = controller::with(|c| {
            let r = c.record_mut()?;
            r.phase = RecPhase::Saving;
            Some(r.region.map_or(0, |(s, _)| s))
        })
        .unwrap_or(0);
        self.as_mut().sync();
        let thread = self.qt_thread();
        let guard = JobGuard::start();
        context::get().runtime.spawn_blocking(move || {
            let result = r.stop();
            let _ = thread.queue(move |mut o| {
                drop(guard);
                match result {
                    Ok(done) => o.as_mut().recording_saved(done, screen),
                    Err(e) => {
                        controller::with(|c| c.record_mut().map(RecordSession::reselect));
                        o.as_mut().sync();
                        o.as_mut()
                            .error(&format!("Could not save the recording: {e}"));
                    }
                }
            });
        });
    }

    /// The MP4 is written: hand it to Quick access and History, close the overlay.
    pub(super) fn recording_saved(self: Pin<&mut Self>, done: Recorded, screen: usize) {
        let message = format!(
            "Saved {} recording",
            recap_core::capture::format_mm_ss(done.duration)
        );
        println!("{message} to {}", naming::contract_tilde(&done.path));
        controller::with(|c| c.close());
        captures::media_finished(
            Capture::Video {
                path: done.path,
                size: done.size,
                duration: done.duration,
                audio: done.audio,
            },
            done.bytes,
            done.thumb,
            Toast::ok(message, "video"),
            screen,
        );
        self.close();
    }

    /// Tell the tray whether a recording is running (architecture §02 › System tray icon).
    pub(super) fn publish_tray(&self) {
        let phase = controller::with(|c| c.record().map(|r| r.phase));
        let recording = phase
            .filter(|p| p.is_recording())
            .zip(self.recorder.as_ref())
            .map(|(p, r)| crate::tray::Recording {
                seconds: r.elapsed().as_secs(),
                paused: p == RecPhase::Paused,
            });
        crate::tray::set_recording(recording);
    }

    pub(super) fn record_tick(mut self: Pin<&mut Self>) {
        self.publish_tray();
        let (time, meta, levels, muted) = match &self.recorder {
            Some(r) => {
                let c = r.config();
                (
                    recap_core::capture::format_mm_ss(r.elapsed()),
                    format!(
                        "{}×{} · {} fps · {:.1} MB",
                        c.size.width,
                        c.size.height,
                        c.fps,
                        r.bytes() as f64 / (1024.0 * 1024.0)
                    ),
                    r.levels(),
                    r.mic_muted(),
                )
            }
            None => ("00:00".to_owned(), String::new(), (0.0, 0.0), false),
        };
        set!(self, rec_time, qs(&time), rec_time_changed);
        set!(self, rec_meta, qs(&meta), rec_meta_changed);
        set!(
            self,
            rec_level_system,
            levels.0 as f64,
            rec_level_system_changed
        );
        set!(self, rec_level_mic, levels.1 as f64, rec_level_mic_changed);
        set!(self, rec_mic_muted, muted, rec_mic_muted_changed);
    }

    /// The recording phase and countdown setting (part of `sync`).
    pub(super) fn sync_record(mut self: Pin<&mut Self>) {
        let rec_phase = controller::with(|c| c.record().map_or("", |r| r.phase.id()));
        set!(self, rec_phase, qs(rec_phase), rec_phase_changed);
        let countdown = context::get().settings.get().recording.countdown;
        set!(self, rec_countdown, countdown, rec_countdown_changed);
    }
}
