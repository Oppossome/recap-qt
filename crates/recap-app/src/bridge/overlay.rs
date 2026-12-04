//! `Overlay` QML singleton: shows the [`AppController`](crate::controller) state to the
//! overlay windows (Capture menu, capture tool) and forwards their input.
//!
//! QML works in logical pixels of each screen; the controller in device pixels. This is the
//! only place that converts (architecture §07).

use std::pin::Pin;

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{QPointF, QRectF, QString};
use recap_capture::{CaptureError, WindowInfo};
use recap_core::selection::{CursorHint, Phase};
use recap_core::settings::EnterAction;
use recap_core::{FrozenDesktop, PxPoint, PxRect, fsutil, naming};

use crate::bridge::native;
use crate::context;
use crate::controller::{self, EscapeOutcome, Mode, OverlayState};

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
        include!("cxx-qt-lib/qrectf.h");
        type QRectF = cxx_qt_lib::QRectF;
        include!("cxx-qt-lib/qpointf.h");
        type QPointF = cxx_qt_lib::QPointF;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[qml_singleton]
        /// `idle`, `freezing`, `menu` or `screenshot`.
        #[qproperty(QString, state, READ, NOTIFY)]
        /// Bumped when the frozen frames change.
        #[qproperty(i32, generation, READ, NOTIFY)]
        #[qproperty(i32, menu_screen, READ, NOTIFY)]
        /// Screen for toasts and keyboard focus.
        #[qproperty(i32, focus_screen, READ, NOTIFY)]
        #[qproperty(i32, pointer_screen, READ, NOTIFY)]
        /// Pointer position on `pointer_screen` (logical px).
        #[qproperty(QPointF, pointer, READ, NOTIFY)]
        /// Capture tool: the screen with the selection, or -1.
        #[qproperty(i32, active_screen, READ, NOTIFY)]
        /// Capture tool: `select` or `edit`.
        #[qproperty(QString, phase, READ, NOTIFY)]
        /// Capture tool: the selection on `active_screen` (logical px).
        #[qproperty(QRectF, selection, READ, NOTIFY)]
        /// `W × H` of the selection in device pixels.
        #[qproperty(QString, size_label, READ, NOTIFY)]
        /// Capture tool: the window under the pointer on `pointer_screen`, while choosing.
        #[qproperty(QRectF, hover_rect, READ, NOTIFY)]
        /// `Title · W × H`, empty when no window is hovered.
        #[qproperty(QString, hover_label, READ, NOTIFY)]
        #[qproperty(bool, dragging, READ, NOTIFY)]
        /// A `Qt::CursorShape` value.
        #[qproperty(i32, cursor, READ, NOTIFY)]
        #[qproperty(bool, crosshair_guides, READ, NOTIFY)]
        /// Window snapping is on and the desktop told us where windows are.
        #[qproperty(bool, can_snap, READ, NOTIFY)]
        type Overlay = super::OverlayRust;

        /// Freeze the screens and open the Capture menu.
        #[qinvokable]
        fn start(self: Pin<&mut Overlay>);
        /// A mode card was chosen: `screenshot`, `record`, `ocr`, `colour`.
        #[qinvokable]
        fn choose_mode(self: Pin<&mut Overlay>, mode: QString);
        /// `Esc`: one step back (see FEATURES › 02 › Esc order).
        #[qinvokable]
        fn escape(self: Pin<&mut Overlay>);
        #[qinvokable]
        fn pointer_entered(self: Pin<&mut Overlay>, screen: i32);
        #[qinvokable]
        fn pointer_moved(self: Pin<&mut Overlay>, screen: i32, x: f64, y: f64);
        #[qinvokable]
        fn pointer_pressed(self: Pin<&mut Overlay>, screen: i32, x: f64, y: f64);
        #[qinvokable]
        fn pointer_released(self: Pin<&mut Overlay>, screen: i32, x: f64, y: f64);
        /// `Space`: select the whole of `screen`.
        #[qinvokable]
        fn select_full(self: Pin<&mut Overlay>, screen: i32);

        /// `Enter`: the action chosen in Settings (copy by default).
        #[qinvokable]
        fn confirm(self: Pin<&mut Overlay>);
        #[qinvokable]
        fn copy(self: Pin<&mut Overlay>);
        #[qinvokable]
        fn save(self: Pin<&mut Overlay>);

        /// Show a toast with `icon`; `tone` is `ok`, `info` or `error`.
        #[qsignal]
        fn toast(self: Pin<&mut Overlay>, text: QString, icon: QString, tone: QString);
    }

    impl cxx_qt::Threading for Overlay {}
}

pub struct OverlayRust {
    state: QString,
    generation: i32,
    menu_screen: i32,
    focus_screen: i32,
    pointer_screen: i32,
    pointer: QPointF,
    active_screen: i32,
    phase: QString,
    selection: QRectF,
    size_label: QString,
    hover_rect: QRectF,
    hover_label: QString,
    dragging: bool,
    cursor: i32,
    crosshair_guides: bool,
    can_snap: bool,
    /// Our image is on the clipboard: keep running until someone else takes it.
    holding_clipboard: bool,
}

impl Default for OverlayRust {
    fn default() -> Self {
        Self {
            state: QString::from("idle"),
            generation: 0,
            menu_screen: 0,
            focus_screen: 0,
            pointer_screen: -1,
            pointer: QPointF::default(),
            active_screen: -1,
            phase: QString::from("select"),
            selection: QRectF::default(),
            size_label: QString::default(),
            hover_rect: QRectF::default(),
            hover_label: QString::default(),
            dragging: false,
            cursor: 0,
            crosshair_guides: true,
            can_snap: false,
            holding_clipboard: false,
        }
    }
}

/// `Qt::CursorShape` values.
fn qt_cursor(c: CursorHint) -> i32 {
    match c {
        CursorHint::Arrow => 0,
        CursorHint::Crosshair => 2,
        CursorHint::ResizeVertical => 5,
        CursorHint::ResizeHorizontal => 6,
        CursorHint::ResizeDiagonalUp => 7,
        CursorHint::ResizeDiagonalDown => 8,
        CursorHint::Grab => 17,
        CursorHint::Grabbing => 18,
    }
}

fn to_logical(r: PxRect, scale: f64) -> QRectF {
    QRectF::new(
        r.x as f64 / scale,
        r.y as f64 / scale,
        r.width as f64 / scale,
        r.height as f64 / scale,
    )
}

fn screen_index(screen: i32) -> Option<usize> {
    usize::try_from(screen).ok()
}

impl qobject::Overlay {
    fn start(mut self: Pin<&mut Self>) {
        if !controller::with(|c| c.begin_freeze()) {
            return;
        }
        self.as_mut().sync();

        let ctx = context::get().clone();
        let screens = native::screens();
        let menu_screen = native::primary_screen();
        let thread = self.qt_thread();
        let runtime = ctx.runtime.handle().clone();
        runtime.spawn_blocking(move || {
            let result = ctx.capture.freeze(&screens);
            // Snapping is optional: a failing window list only disables it.
            let windows = if ctx.settings.get().capture.window_snapping {
                ctx.capture.windows().unwrap_or_else(|e| {
                    eprintln!("recap: window list unavailable: {e}");
                    Vec::new()
                })
            } else {
                Vec::new()
            };
            let queued = thread.queue(move |overlay| overlay.frozen(result, windows, menu_screen));
            if queued.is_err() {
                eprintln!("recap: overlay went away before the screens were frozen");
            }
        });
    }

    fn frozen(
        mut self: Pin<&mut Self>,
        result: Result<FrozenDesktop, CaptureError>,
        windows: Vec<WindowInfo>,
        menu_screen: usize,
    ) {
        match result {
            Ok(desktop) => {
                controller::with(|c| c.frozen(desktop, &windows, menu_screen));
                self.as_mut().sync();
            }
            Err(e) => {
                controller::with(|c| c.freeze_failed());
                self.as_mut().sync();
                // No overlay is up to show a toast on.
                eprintln!("recap: could not capture the screen: {e}");
                self.exit_when_idle(1);
            }
        }
    }

    fn choose_mode(mut self: Pin<&mut Self>, mode: QString) {
        let Some(mode) = Mode::from_id(&mode.to_string()) else {
            return;
        };
        if controller::with(|c| c.choose_mode(mode)) {
            self.as_mut().sync();
        } else {
            self.as_mut().toast(
                QString::from(&format!("{} is not built yet", mode.label())),
                QString::from("info"),
                QString::from("info"),
            );
        }
    }

    fn escape(mut self: Pin<&mut Self>) {
        let outcome = controller::with(|c| c.escape());
        self.as_mut().sync();
        if outcome == EscapeOutcome::Cancelled {
            // "Cancelled — screens unfrozen": nothing is left on screen to show it.
            println!("Cancelled — screens unfrozen");
            self.exit_when_idle(0);
        }
    }

    fn pointer_entered(mut self: Pin<&mut Self>, screen: i32) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        controller::with(|c| c.pointer_entered(screen));
        self.as_mut().sync();
    }

    fn pointer_moved(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pointer_moved(screen, p)
        });
        self.as_mut().rust_mut().pointer = QPointF::new(x, y);
        self.as_mut().pointer_changed();
        self.as_mut().sync();
    }

    fn pointer_pressed(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pointer_pressed(screen, p)
        });
        self.as_mut().sync();
    }

    fn pointer_released(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pointer_released(screen, p)
        });
        self.as_mut().sync();
    }

    fn select_full(mut self: Pin<&mut Self>, screen: i32) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        controller::with(|c| c.select_full(screen));
        self.as_mut().sync();
    }

    fn confirm(self: Pin<&mut Self>) {
        match context::get().settings.get().capture.enter_action {
            EnterAction::Copy => self.finish(true, false),
            EnterAction::Save => self.finish(false, true),
            EnterAction::CopyAndSave => self.finish(true, true),
        }
    }

    fn copy(self: Pin<&mut Self>) {
        self.finish(true, false);
    }

    fn save(self: Pin<&mut Self>) {
        self.finish(false, true);
    }

    /// Copy and/or save the selection, then close the overlay.
    ///
    /// Until Quick access exists (milestone 4) there is nothing to hand the capture to,
    /// so the result is reported on stdout.
    fn finish(mut self: Pin<&mut Self>, copy: bool, save: bool) {
        let Some(frame) = controller::with(|c| c.selected_frame()) else {
            return;
        };
        let size = frame.size().label();

        // Save first: if it fails the overlay stays up and the error is shown on it.
        if save {
            let files = context::get().settings.get().files.clone();
            let path = naming::next_path(
                &files.screenshots_path(),
                &files.screenshot_pattern,
                naming::now_local(),
                "png",
            );
            let written = frame
                .to_png()
                .map_err(|e| e.to_string())
                .and_then(|png| fsutil::write_atomic(&path, &png).map_err(|e| e.to_string()));
            if let Err(e) = written {
                eprintln!("recap: could not save {}: {e}", path.display());
                self.as_mut().toast(
                    QString::from(&format!("Could not save: {e}")),
                    QString::from("warn"),
                    QString::from("error"),
                );
                return;
            }
            println!("Saved to {}", naming::contract_tilde(&path));
        }

        // The clipboard needs a recent input event of a focused window: set it while the
        // overlay is still up.
        if copy {
            if native::set_clipboard_image(&frame) {
                println!("Copied {size} to clipboard");
                self.as_mut().rust_mut().holding_clipboard = true;
            } else {
                self.as_mut().toast(
                    QString::from("Could not copy to the clipboard"),
                    QString::from("warn"),
                    QString::from("error"),
                );
                return;
            }
        }

        controller::with(|c| c.close());
        self.as_mut().sync();
        self.exit_when_idle(0);
    }

    /// Recap has no resident daemon yet (milestone 10), so the process ends with the
    /// overlay, except while it is still serving the clipboard.
    fn exit_when_idle(self: Pin<&mut Self>, code: i32) {
        if self.holding_clipboard && code == 0 {
            native::quit_when_clipboard_lost();
        } else {
            native::quit_application(code);
        }
    }

    fn device_point(c: &controller::AppController, screen: usize, x: f64, y: f64) -> PxPoint {
        let s = c.scale(screen);
        PxPoint::new((x * s).round() as i32, (y * s).round() as i32)
    }

    /// Copy the controller's state into the properties, notifying only what changed.
    fn sync(mut self: Pin<&mut Self>) {
        struct View {
            state: &'static str,
            generation: i32,
            menu_screen: i32,
            focus_screen: i32,
            pointer_screen: i32,
            active_screen: i32,
            phase: &'static str,
            selection: QRectF,
            size_label: String,
            hover_rect: QRectF,
            hover_label: String,
            dragging: bool,
            cursor: i32,
            can_snap: bool,
        }

        let v = controller::with(|c| {
            let active = c.active_screen();
            let pointer = c.pointer_screen();
            let (phase, selection, size_label, dragging) = active
                .and_then(|i| Some((i, c.select(i)?)))
                .and_then(|(i, s)| {
                    let r = s.selection()?;
                    let phase = if s.phase() == Phase::Edit {
                        "edit"
                    } else {
                        "select"
                    };
                    Some((
                        phase,
                        to_logical(r, c.scale(i)),
                        r.size().label(),
                        s.is_dragging(),
                    ))
                })
                .unwrap_or(("select", QRectF::default(), String::new(), false));
            let (hover_rect, hover_label, cursor) = pointer
                .and_then(|i| Some((i, c.select(i)?)))
                .map(|(i, s)| {
                    let cursor = if c.state() == OverlayState::Screenshot {
                        qt_cursor(s.cursor())
                    } else {
                        0
                    };
                    match s.hovered_window() {
                        Some(w) if active.is_none() => (
                            to_logical(w.rect, c.scale(i)),
                            format!("{}  ·  {}", w.title, w.rect.size().label()),
                            cursor,
                        ),
                        _ => (QRectF::default(), String::new(), cursor),
                    }
                })
                .unwrap_or((QRectF::default(), String::new(), 0));
            View {
                state: c.state().id(),
                generation: c.generation() as i32,
                menu_screen: c.menu_screen() as i32,
                focus_screen: c.focus_screen() as i32,
                pointer_screen: pointer.map_or(-1, |p| p as i32),
                active_screen: active.map_or(-1, |a| a as i32),
                phase,
                selection,
                size_label,
                hover_rect,
                hover_label,
                dragging,
                cursor,
                can_snap: c.can_snap(),
            }
        });

        macro_rules! set {
            ($field:ident, $value:expr, $notify:ident) => {{
                let value = $value;
                if self.$field != value {
                    self.as_mut().rust_mut().$field = value;
                    self.as_mut().$notify();
                }
            }};
        }

        set!(state, QString::from(v.state), state_changed);
        set!(generation, v.generation, generation_changed);
        set!(menu_screen, v.menu_screen, menu_screen_changed);
        set!(focus_screen, v.focus_screen, focus_screen_changed);
        set!(pointer_screen, v.pointer_screen, pointer_screen_changed);
        set!(active_screen, v.active_screen, active_screen_changed);
        set!(phase, QString::from(v.phase), phase_changed);
        set!(selection, v.selection, selection_changed);
        set!(size_label, QString::from(&v.size_label), size_label_changed);
        set!(hover_rect, v.hover_rect, hover_rect_changed);
        set!(
            hover_label,
            QString::from(&v.hover_label),
            hover_label_changed
        );
        set!(dragging, v.dragging, dragging_changed);
        set!(cursor, v.cursor, cursor_changed);
        set!(can_snap, v.can_snap, can_snap_changed);
        let guides = context::get().settings.get().capture.crosshair_guides;
        set!(crosshair_guides, guides, crosshair_guides_changed);
    }
}
