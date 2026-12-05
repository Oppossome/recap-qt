//! `Overlay` QML singleton: shows the [`AppController`](crate::controller) state to the
//! overlay windows (Capture menu, capture tool) and forwards their input.
//!
//! QML works in logical pixels of each screen; the controller in device pixels. This is the
//! only place that converts (architecture §07).

use std::path::PathBuf;
use std::pin::Pin;
use std::sync::Arc;
use std::time::{Duration, Instant};

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{QList, QPointF, QRectF, QString, QStringList};
use recap_annotate::{Rgba, STROKE_SIZES, Style, Tool};
use recap_capture::screencast::{Crop, Screencast};
use recap_capture::{CaptureError, WindowInfo};
use recap_core::colour::format_colour;
use recap_core::quick_access::CardId;
use recap_core::selection::{CursorHint, Phase};
use recap_core::settings::{AnnotationDefaults, ColourFormat, EnterAction, Stroke};
use recap_core::{Capture, Frame, FrozenDesktop, PxPoint, PxRect, fsutil, naming};
use recap_media::{RecordConfig, Recorded, Recorder};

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
        include!("cxx-qt-lib/qlist.h");
        type QList_QRectF = cxx_qt_lib::QList<cxx_qt_lib::QRectF>;
        include!("cxx-qt-lib/qstringlist.h");
        type QStringList = cxx_qt_lib::QStringList;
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
        /// Bumped when the annotations need redrawing (`AnnotationCanvas.revision`).
        #[qproperty(i32, annotation_rev, READ, NOTIFY)]
        /// Annotation tool id (`select`, `pen`, `arrow`…).
        #[qproperty(QString, tool, READ, NOTIFY)]
        /// Annotation colour, `#rrggbb`.
        #[qproperty(QString, colour, READ, NOTIFY)]
        /// Stroke size: 2, 4 or 8.
        #[qproperty(i32, stroke_size, READ, NOTIFY)]
        #[qproperty(bool, can_undo, READ, NOTIFY)]
        #[qproperty(bool, can_redo, READ, NOTIFY)]
        /// An annotation is selected (Delete removes it).
        #[qproperty(bool, shape_selected, READ, NOTIFY)]
        /// Text is being typed: QML shows an editor at `text_pos`.
        #[qproperty(bool, text_editing, READ, NOTIFY)]
        /// Where the text starts, logical px on `active_screen`.
        #[qproperty(QPointF, text_pos, READ, NOTIFY)]
        /// Font size of the text being typed, logical px.
        #[qproperty(f64, text_font_px, READ, NOTIFY)]
        #[qproperty(QString, text_colour, READ, NOTIFY)]
        // --- Grab text
        /// The screen with the region being read.
        #[qproperty(i32, ocr_screen, READ, NOTIFY)]
        /// The region, logical px on `ocr_screen`; empty when there is none.
        #[qproperty(QRectF, ocr_rect, READ, NOTIFY)]
        /// `W × H` of the region in device pixels.
        #[qproperty(QString, ocr_size_label, READ, NOTIFY)]
        /// `""` (no region), `dragging`, `scanning` or `done`.
        #[qproperty(QString, ocr_state, READ, NOTIFY)]
        #[qproperty(QString, ocr_text, READ, NOTIFY)]
        #[qproperty(i32, ocr_words, READ, NOTIFY)]
        #[qproperty(i32, ocr_line_count, READ, NOTIFY)]
        /// Language badge, e.g. `EN`.
        #[qproperty(QString, ocr_language, READ, NOTIFY)]
        /// One box per recognised line, logical px on `ocr_screen`.
        #[qproperty(QList_QRectF, ocr_boxes, READ, NOTIFY)]
        // --- Pick colour
        /// The pixel under the loupe, `#rrggbb`, and as it would be copied.
        #[qproperty(QString, pick_colour, READ, NOTIFY)]
        #[qproperty(QString, pick_label, READ, NOTIFY)]
        /// Recent picks, newest first: swatch colours and their copied values.
        #[qproperty(QStringList, picks, READ, NOTIFY)]
        #[qproperty(QStringList, pick_labels, READ, NOTIFY)]
        // --- Recording
        /// `starting`, `select`, `countdown`, `live`, `paused` or `saving`.
        #[qproperty(QString, rec_phase, READ, NOTIFY)]
        /// `MM:SS` recorded so far.
        #[qproperty(QString, rec_time, READ, NOTIFY)]
        /// `W×H · 30 fps · 1.2 MB`.
        #[qproperty(QString, rec_meta, READ, NOTIFY)]
        /// Meter levels 0–1.
        #[qproperty(f64, rec_level_system, READ, NOTIFY)]
        #[qproperty(f64, rec_level_mic, READ, NOTIFY)]
        /// Which audio this recording has, and whether the mic is muted.
        #[qproperty(bool, rec_system, READ, NOTIFY)]
        #[qproperty(bool, rec_mic, READ, NOTIFY)]
        #[qproperty(bool, rec_mic_muted, READ, NOTIFY)]
        /// Settings › Recording › Countdown.
        #[qproperty(bool, rec_countdown, READ, NOTIFY)]
        type Overlay = super::OverlayRust;

        /// Freeze the screens and open the Capture menu, or go straight to `mode`
        /// (`screenshot`, `record`, `ocr`, `colour`; empty for the menu).
        #[qinvokable]
        fn start(self: Pin<&mut Overlay>, mode: QString);
        /// Pin the selection to the screen (Ctrl+P) and close the overlay.
        #[qinvokable]
        fn pin(self: Pin<&mut Overlay>);
        /// A mode card was chosen: `screenshot`, `record`, `ocr`, `colour`.
        #[qinvokable]
        fn choose_mode(self: Pin<&mut Overlay>, mode: QString);
        /// `Esc`: one step back (see FEATURES › 02 › Esc order).
        #[qinvokable]
        fn escape(self: Pin<&mut Overlay>);
        /// Make the overlay window named `object_name` a full-screen layer surface (above
        /// panels). Call before it is first shown. False where layer shell is unavailable.
        #[qinvokable]
        fn prepare_window(self: &Overlay, object_name: &QString) -> bool;
        /// Give that window the keyboard, or take it away.
        #[qinvokable]
        fn set_keyboard(self: &Overlay, object_name: &QString, keyboard: bool);
        /// `Ctrl+E`: flatten the region with its annotations and open it in a new Editor.
        #[qinvokable]
        fn open_editor(self: Pin<&mut Overlay>);
        /// Close the overlay and unfreeze the screens without a word (H opens History).
        #[qinvokable]
        fn leave(self: Pin<&mut Overlay>);
        #[qinvokable]
        fn pointer_entered(self: Pin<&mut Overlay>, screen: i32);
        /// `shift` constrains shapes (45° lines, squares, circles).
        #[qinvokable]
        fn pointer_moved(self: Pin<&mut Overlay>, screen: i32, x: f64, y: f64, shift: bool);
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

        /// Pick an annotation tool by id.
        #[qinvokable]
        fn set_tool(self: Pin<&mut Overlay>, tool: QString);
        /// A tool key (`V`, `P`, `A`…) was pressed without modifiers. True if it chose one.
        #[qinvokable]
        fn tool_key(self: Pin<&mut Overlay>, key: QString) -> bool;
        /// `#rrggbb`; also recolours the selected annotation.
        #[qinvokable]
        fn set_colour(self: Pin<&mut Overlay>, colour: QString);
        /// 2, 4 or 8; also applies to the selected annotation.
        #[qinvokable]
        fn set_stroke_size(self: Pin<&mut Overlay>, size: i32);
        #[qinvokable]
        fn undo(self: Pin<&mut Overlay>);
        #[qinvokable]
        fn redo(self: Pin<&mut Overlay>);
        /// `Delete` / `Backspace`: remove the selected annotation. True if one was removed.
        #[qinvokable]
        fn delete_selected(self: Pin<&mut Overlay>) -> bool;
        /// The text being typed changed.
        #[qinvokable]
        fn set_draft_text(self: Pin<&mut Overlay>, text: QString);
        /// `Enter` in the text editor.
        #[qinvokable]
        fn commit_text(self: Pin<&mut Overlay>);
        /// `Esc` in the text editor.
        #[qinvokable]
        fn cancel_text(self: Pin<&mut Overlay>);

        /// Grab text: drop the region and read another.
        #[qinvokable]
        fn ocr_new_area(self: Pin<&mut Overlay>);
        /// Copy (edited) text; `one_line` joins the lines with spaces.
        #[qinvokable]
        fn copy_text(self: Pin<&mut Overlay>, text: QString, one_line: bool);
        /// Pick colour: the loupe aims at (`x`, `y`), logical px on `screen`.
        #[qinvokable]
        fn pick_aim(self: Pin<&mut Overlay>, screen: i32, x: f64, y: f64);
        /// Click: copy the aimed colour and add it to the recent picks.
        #[qinvokable]
        fn pick(self: Pin<&mut Overlay>);
        /// Copy recent pick `index` again.
        #[qinvokable]
        fn copy_pick(self: Pin<&mut Overlay>, index: i32);
        /// The colour format changed (Settings or the switch): relabel.
        #[qinvokable]
        fn refresh_picks(self: Pin<&mut Overlay>);

        /// Recording: whether `screen` is shared (only shared screens can be recorded).
        #[qinvokable]
        fn is_shared(self: &Overlay, screen: i32) -> bool;
        /// The countdown ended (or was skipped): start recording.
        #[qinvokable]
        fn record_begin(self: Pin<&mut Overlay>);
        /// `Space`: pause or resume.
        #[qinvokable]
        fn record_toggle_pause(self: Pin<&mut Overlay>);
        /// `Ctrl+Enter`: stop and save.
        #[qinvokable]
        fn record_stop(self: Pin<&mut Overlay>);
        /// Back to zero, recording.
        #[qinvokable]
        fn record_restart(self: Pin<&mut Overlay>);
        /// `Esc`: throw the recording away and choose an area again.
        #[qinvokable]
        fn record_discard(self: Pin<&mut Overlay>);
        /// Mute or unmute the microphone while recording.
        #[qinvokable]
        fn record_toggle_mic(self: Pin<&mut Overlay>);
        /// Refresh the timer, size and meters (QML calls this a few times a second).
        #[qinvokable]
        fn record_tick(self: Pin<&mut Overlay>);
        /// Only this rectangle of the window takes the pointer (empty: all of it).
        #[qinvokable]
        fn set_input_region(self: &Overlay, object_name: &QString, x: f64, y: f64, w: f64, h: f64);
        /// Keyboard for the window: 0 none, 1 exclusive, 2 after a click.
        #[qinvokable]
        fn set_keyboard_mode(self: &Overlay, object_name: &QString, mode: i32);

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
    annotation_rev: i32,
    tool: QString,
    colour: QString,
    stroke_size: i32,
    can_undo: bool,
    can_redo: bool,
    shape_selected: bool,
    text_editing: bool,
    text_pos: QPointF,
    text_font_px: f64,
    text_colour: QString,
    ocr_screen: i32,
    ocr_rect: QRectF,
    ocr_size_label: QString,
    ocr_state: QString,
    ocr_text: QString,
    ocr_words: i32,
    ocr_line_count: i32,
    ocr_language: QString,
    ocr_boxes: QList<QRectF>,
    pick_colour: QString,
    pick_label: QString,
    picks: QStringList,
    pick_labels: QStringList,
    /// The pixel under the loupe.
    aimed: Option<[u8; 3]>,
    rec_phase: QString,
    rec_time: QString,
    rec_meta: QString,
    rec_level_system: f64,
    rec_level_mic: f64,
    rec_system: bool,
    rec_mic: bool,
    rec_mic_muted: bool,
    rec_countdown: bool,
    /// The live screens while recording, and the recording itself.
    cast: Option<Arc<dyn Screencast>>,
    recorder: Option<Recorder>,
    /// The recorder is being started (it waits for the first frame).
    rec_starting: bool,
    /// Recent picks, newest first (at most 8).
    recent: Vec<[u8; 3]>,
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
            annotation_rev: 0,
            tool: QString::from("arrow"),
            colour: QString::from("#ff4d5e"),
            stroke_size: 4,
            can_undo: false,
            can_redo: false,
            shape_selected: false,
            text_editing: false,
            text_pos: QPointF::default(),
            text_font_px: 16.0,
            text_colour: QString::from("#ff4d5e"),
            ocr_screen: 0,
            ocr_rect: QRectF::default(),
            ocr_size_label: QString::default(),
            ocr_state: QString::default(),
            ocr_text: QString::default(),
            ocr_words: 0,
            ocr_line_count: 0,
            ocr_language: QString::default(),
            ocr_boxes: QList::default(),
            pick_colour: QString::default(),
            pick_label: QString::default(),
            picks: QStringList::default(),
            pick_labels: QStringList::default(),
            aimed: None,
            recent: Vec::new(),
            rec_phase: QString::default(),
            rec_time: QString::from("00:00"),
            rec_meta: QString::default(),
            rec_level_system: 0.0,
            rec_level_mic: 0.0,
            rec_system: false,
            rec_mic: false,
            rec_mic_muted: false,
            rec_countdown: true,
            cast: None,
            recorder: None,
            rec_starting: false,
        }
    }
}

/// The starting style from Settings › Annotation.
fn style_from_settings(d: &AnnotationDefaults) -> Style {
    Style {
        tool: Tool::from(d.tool),
        colour: Rgba::parse_hex(&d.colour).unwrap_or(Style::default().colour),
        size: d.stroke.width() as f64,
    }
}

fn stroke_for(size: f64) -> Stroke {
    match size as u32 {
        0..=2 => Stroke::Thin,
        3..=4 => Stroke::Medium,
        _ => Stroke::Thick,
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
        CursorHint::Move => 9,
        CursorHint::Text => 4,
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

/// How long the desktop may take to list its windows. Later, snapping is off for that
/// capture only.
const WINDOW_LIST_DEADLINE: Duration = Duration::from_millis(250);

type Listing = std::thread::JoinHandle<(
    &'static str,
    Result<Vec<recap_capture::windows::ListedWindow>, CaptureError>,
)>;

impl qobject::Overlay {
    /// Windows to snap to, in global device pixels. The backend's own list wins (the test
    /// backend has one); otherwise the desktop's, placed on the frozen screens. Snapping is
    /// optional: any failure only turns it off.
    fn snap_windows(
        ctx: &context::AppContext,
        listing: Option<Listing>,
        screens: &[recap_capture::ScreenLayout],
        frozen: &Result<FrozenDesktop, CaptureError>,
    ) -> Vec<WindowInfo> {
        let own = ctx.capture.windows().unwrap_or_else(|e| {
            eprintln!("recap: window list unavailable: {e}");
            Vec::new()
        });
        if !own.is_empty() {
            return own;
        }
        let (Some(listing), Ok(desktop)) = (listing, frozen) else {
            return Vec::new();
        };
        match listing.join() {
            Ok((name, Ok(list))) => {
                let windows = recap_capture::windows::to_device(&list, screens, desktop);
                if std::env::var_os("RECAP_DEBUG").is_some() {
                    eprintln!("recap: {name} listed {} windows", windows.len());
                }
                windows
            }
            Ok((name, Err(e))) => {
                eprintln!("recap: no window snapping this time ({name}: {e})");
                Vec::new()
            }
            Err(_) => Vec::new(),
        }
    }

    fn start(mut self: Pin<&mut Self>, mode: QString) {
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
            // The window list is read while the screens freeze, so both show the same
            // moment (architecture §04 › Window snapping).
            let snapping = ctx.settings.get().capture.window_snapping;
            let listing = snapping
                .then(|| ctx.windows.clone())
                .flatten()
                .map(|source| {
                    let deadline = Instant::now() + WINDOW_LIST_DEADLINE;
                    std::thread::spawn(move || (source.name(), source.windows(deadline)))
                });
            let result = ctx.capture.freeze(&screens);
            let windows = if snapping {
                Self::snap_windows(&ctx, listing, &screens, &result)
            } else {
                Vec::new()
            };
            let queued = thread.queue(move |overlay| {
                overlay.frozen(result, windows, menu_screen, mode);
            });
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
        mode: QString,
    ) {
        match result {
            Ok(desktop) => {
                controller::with(|c| c.frozen(desktop, &windows, menu_screen));
                if mode.is_empty() {
                    self.as_mut().sync();
                } else {
                    // A shortcut for one mode: skip the menu.
                    self.as_mut().choose_mode(mode);
                }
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
        let style = style_from_settings(&context::get().settings.get().annotation);
        let chosen = controller::with(|c| {
            if mode == Mode::Screenshot {
                c.set_style(style);
            }
            c.choose_mode(mode)
        });
        if chosen {
            self.as_mut().sync();
            if mode == Mode::Record {
                self.as_mut().start_cast();
            }
        } else {
            self.as_mut().toast(
                QString::from(&format!("{} is not built yet", mode.label())),
                QString::from("info"),
                QString::from("info"),
            );
        }
    }

    fn prepare_window(&self, object_name: &QString) -> bool {
        // The screen with the menu takes the keyboard when it shows (set_keyboard).
        native::setup_layer_fullscreen(object_name, false)
    }

    fn set_keyboard(&self, object_name: &QString, keyboard: bool) {
        native::set_layer_keyboard(object_name, keyboard);
    }

    fn open_editor(mut self: Pin<&mut Self>) {
        let Some(frame) = self.as_mut().flattened() else {
            return;
        };
        let settings = context::get().settings.get();
        let planned = naming::next_path(
            &settings.files.screenshots_path(),
            &settings.files.screenshot_pattern,
            naming::now_local(),
            "png",
        );
        let name = planned
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_else(|| "Screenshot.png".into());
        crate::bridge::windows::open_editor(crate::bridge::windows::EditorInput {
            frame: Arc::new(frame),
            name,
        });
        controller::with(|c| c.close());
        self.as_mut().sync();
        self.exit_when_idle(0);
    }

    /// The chosen region with its annotations drawn in (no selection outlines).
    fn flattened(mut self: Pin<&mut Self>) -> Option<Frame> {
        let (region, at, ops) = controller::with(|c| c.flatten())?;
        if ops.is_empty() {
            return Some(region);
        }
        let frame = crate::qt_painter::render_over(&region, at, &ops);
        if frame.is_none() {
            self.as_mut().toast(
                QString::from("Could not draw the annotations"),
                QString::from("warn"),
                QString::from("error"),
            );
        }
        frame
    }

    // ----- Recording (04) ---------------------------------------------------------------

    fn qs(s: &str) -> QString {
        QString::from(s)
    }

    fn error(mut self: Pin<&mut Self>, text: &str) {
        eprintln!("recap: {text}");
        self.as_mut()
            .toast(Self::qs(text), Self::qs("warn"), Self::qs("error"));
    }

    /// Record was chosen: ask for the live screens (the portal may show its dialog; the
    /// overlay stays hidden meanwhile).
    fn start_cast(self: Pin<&mut Self>) {
        let ctx = context::get().clone();
        let screens = native::screens();
        let count = screens.len();
        let thread = self.qt_thread();
        ctx.runtime.spawn_blocking({
            let ctx = ctx.clone();
            move || {
                let result = ctx.capture.screencast(&screens).inspect(|cast| {
                    // Wait for the streams to report their size (the first frames).
                    let deadline = std::time::Instant::now() + std::time::Duration::from_secs(3);
                    while cast.sizes().iter().all(Option::is_none)
                        && std::time::Instant::now() < deadline
                    {
                        std::thread::sleep(std::time::Duration::from_millis(20));
                    }
                });
                let _ = thread.queue(move |mut o| {
                    let still_wanted = controller::with(|c| {
                        c.state() == OverlayState::Record
                            && c.record().phase == crate::recording::RecPhase::Starting
                    });
                    match result {
                        Ok(_) if !still_wanted => {}
                        Ok(cast) => {
                            let mut sizes = cast.sizes();
                            sizes.resize(count, None);
                            o.as_mut().rust_mut().cast = Some(Arc::from(cast));
                            controller::with(|c| c.record_cast_ready(&sizes));
                            o.as_mut().sync();
                        }
                        Err(e) => {
                            // Back to the menu (the screens are still frozen there).
                            controller::with(|c| c.record_failed());
                            let text = match e {
                                CaptureError::Denied => "Recording was not allowed".to_owned(),
                                CaptureError::Unsupported => {
                                    "This desktop cannot record the screen".to_owned()
                                }
                                e => format!("Could not record: {e}"),
                            };
                            o.as_mut().sync();
                            o.as_mut().error(&text);
                        }
                    }
                });
            }
        });
    }

    /// Stop reading the screens (the overlay closed).
    fn end_cast(mut self: Pin<&mut Self>) {
        if let Some(r) = self.as_mut().rust_mut().recorder.take() {
            r.discard();
        }
        self.as_mut().rust_mut().cast = None;
        self.as_mut().rust_mut().rec_starting = false;
    }

    fn is_shared(&self, screen: i32) -> bool {
        screen_index(screen).is_some_and(|s| controller::with(|c| c.record().is_shared(s)))
    }

    /// An area was chosen: the countdown runs in QML, or recording starts now.
    fn area_chosen(self: Pin<&mut Self>) {
        if !context::get().settings.get().recording.countdown {
            self.record_begin();
        }
    }

    fn record_begin(mut self: Pin<&mut Self>) {
        let region = controller::with(|c| {
            (c.state() == OverlayState::Record
                && c.record().phase == crate::recording::RecPhase::Countdown)
                .then(|| c.record().region)
                .flatten()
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
            ffmpeg: std::env::var_os("RECAP_FFMPEG").map_or_else(|| "ffmpeg".into(), PathBuf::from),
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
                    c.state() == OverlayState::Record
                        && c.record().phase == crate::recording::RecPhase::Countdown
                });
                match result {
                    Ok(r) if still_wanted => {
                        let (sys, mic) = (r.config().system_audio, r.config().mic);
                        o.as_mut().rust_mut().recorder = Some(r);
                        o.as_mut().rust_mut().rec_system = sys;
                        o.as_mut().rec_system_changed();
                        o.as_mut().rust_mut().rec_mic = mic;
                        o.as_mut().rec_mic_changed();
                        controller::with(|c| {
                            c.record_mut().phase = crate::recording::RecPhase::Live
                        });
                    }
                    Ok(r) => r.discard(),
                    Err(e) => {
                        controller::with(|c| c.record_mut().reselect());
                        o.as_mut().error(&format!("Could not start recording: {e}"));
                    }
                }
                o.as_mut().record_tick();
                o.as_mut().sync();
            });
        });
    }

    fn record_toggle_pause(mut self: Pin<&mut Self>) {
        use crate::recording::RecPhase;
        let Some(r) = &self.recorder else { return };
        let paused = if r.is_paused() {
            r.resume();
            false
        } else {
            r.pause();
            true
        };
        controller::with(|c| {
            c.record_mut().phase = if paused {
                RecPhase::Paused
            } else {
                RecPhase::Live
            };
        });
        if paused {
            self.as_mut().toast(
                Self::qs("Paused — press Space to resume"),
                Self::qs("pause"),
                Self::qs("info"),
            );
        }
        self.as_mut().record_tick();
        self.as_mut().sync();
    }

    fn record_toggle_mic(mut self: Pin<&mut Self>) {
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
        self.as_mut()
            .toast(Self::qs(text), Self::qs(icon), Self::qs("ok"));
        self.as_mut().record_tick();
    }

    fn record_restart(mut self: Pin<&mut Self>) {
        let Some(mut r) = self.as_mut().rust_mut().recorder.take() else {
            return;
        };
        match r.restart() {
            Ok(()) => {
                self.as_mut().rust_mut().recorder = Some(r);
                controller::with(|c| c.record_mut().phase = crate::recording::RecPhase::Live);
                self.as_mut()
                    .toast(Self::qs("Restarted"), Self::qs("restart"), Self::qs("ok"));
            }
            Err(e) => {
                controller::with(|c| c.record_mut().reselect());
                self.as_mut().error(&format!("Could not restart: {e}"));
            }
        }
        self.as_mut().record_tick();
        self.as_mut().sync();
    }

    /// The recording is gone; choose an area again.
    fn throw_away_recording(mut self: Pin<&mut Self>) {
        if let Some(r) = self.as_mut().rust_mut().recorder.take() {
            r.discard();
        }
        if let Some(cast) = &self.cast {
            cast.set_crop(None);
        }
        self.as_mut().toast(
            Self::qs("Recording discarded"),
            Self::qs("trash"),
            Self::qs("ok"),
        );
    }

    fn record_discard(mut self: Pin<&mut Self>) {
        let recording = controller::with(|c| c.record().phase.is_recording());
        if recording {
            controller::with(|c| c.record_mut().reselect());
            self.as_mut().throw_away_recording();
            self.as_mut().sync();
        }
    }

    fn record_stop(mut self: Pin<&mut Self>) {
        let Some(r) = self.as_mut().rust_mut().recorder.take() else {
            return;
        };
        let screen = controller::with(|c| {
            c.record_mut().phase = crate::recording::RecPhase::Saving;
            c.record().region.map_or(0, |(s, _)| s)
        });
        self.as_mut().sync();
        let thread = self.qt_thread();
        native::job_started();
        context::get().runtime.spawn_blocking(move || {
            let result = r.stop();
            let _ = thread.queue(move |mut o| {
                native::job_finished();
                match result {
                    Ok(done) => o.as_mut().recording_saved(done, screen),
                    Err(e) => {
                        controller::with(|c| c.record_mut().reselect());
                        o.as_mut().sync();
                        o.as_mut()
                            .error(&format!("Could not save the recording: {e}"));
                    }
                }
            });
        });
    }

    /// The MP4 is written: hand it to Quick access and History, close the overlay.
    fn recording_saved(mut self: Pin<&mut Self>, done: Recorded, screen: usize) {
        let name = done
            .path
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_default();
        let message = format!(
            "Saved {} recording",
            recap_core::capture::format_mm_ss(done.duration)
        );
        println!("{message} to {}", naming::contract_tilde(&done.path));
        let settings = context::get().settings.get();
        let thumb = done.thumb.clone();
        controller::with(|c| {
            c.close();
            if settings.quick_access.show_after_capture {
                let capture = Capture::Video {
                    path: done.path.clone(),
                    size: done.size,
                    duration: done.duration,
                    audio: done.audio,
                };
                let (id, pushed_out) =
                    c.add_capture(capture, name.clone(), done.path.clone(), screen);
                crate::bridge::quick_access::discard_files(&pushed_out);
                c.quick_mut(|q| {
                    q.mark_saved(id, done.path.clone(), done.bytes);
                    if let (Some(card), Some(t)) = (q.get_mut(id), &thumb) {
                        card.thumb =
                            Some(Arc::new(t.thumbnail(recap_core::quick_access::THUMB_SIZE)));
                    }
                });
                c.push_quick_toast(message, "video");
                native::set_cards_shown(true);
            }
        });
        crate::history_jobs::add_recording(done.path, done.size, done.bytes, done.duration, thumb);
        self.as_mut().end_cast();
        self.as_mut().sync();
        self.exit_when_idle(0);
    }

    /// Tell the tray whether a recording is running (architecture §02 › System tray icon).
    fn publish_tray(&self) {
        let phase =
            controller::with(|c| (c.state() == OverlayState::Record).then(|| c.record().phase));
        let recording = phase
            .filter(|p| p.is_recording())
            .zip(self.recorder.as_ref())
            .map(|(p, r)| crate::tray::Recording {
                seconds: r.elapsed().as_secs(),
                paused: p == crate::recording::RecPhase::Paused,
            });
        crate::tray::set_recording(recording);
    }

    fn record_tick(mut self: Pin<&mut Self>) {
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
        macro_rules! set {
            ($field:ident, $value:expr, $notify:ident) => {{
                let value = $value;
                if self.$field != value {
                    self.as_mut().rust_mut().$field = value;
                    self.as_mut().$notify();
                }
            }};
        }
        set!(rec_time, Self::qs(&time), rec_time_changed);
        set!(rec_meta, Self::qs(&meta), rec_meta_changed);
        set!(rec_level_system, levels.0 as f64, rec_level_system_changed);
        set!(rec_level_mic, levels.1 as f64, rec_level_mic_changed);
        set!(rec_mic_muted, muted, rec_mic_muted_changed);
    }

    fn set_input_region(&self, object_name: &QString, x: f64, y: f64, w: f64, h: f64) {
        native::set_input_region(
            object_name,
            x.floor() as i32,
            y.floor() as i32,
            w.ceil() as i32,
            h.ceil() as i32,
        );
    }

    fn set_keyboard_mode(&self, object_name: &QString, mode: i32) {
        native::set_layer_keyboard_mode(object_name, mode);
    }

    fn leave(mut self: Pin<&mut Self>) {
        controller::with(|c| c.close());
        self.as_mut().sync();
        self.exit_when_idle(0);
    }

    fn escape(mut self: Pin<&mut Self>) {
        let recording = controller::with(|c| c.state() == OverlayState::Record);
        let outcome = controller::with(|c| c.escape());
        if recording {
            match outcome {
                EscapeOutcome::Discard => self.as_mut().throw_away_recording(),
                EscapeOutcome::ReselectRegion => {
                    if let Some(cast) = &self.cast {
                        cast.set_crop(None);
                    }
                }
                EscapeOutcome::Cancelled => self.as_mut().end_cast(),
                _ => {}
            }
        }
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

    fn pointer_moved(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64, shift: bool) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pointer_moved(screen, p, shift);
            c.ocr_motion(screen, p);
            c.record_mut().motion(screen, p);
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
            c.pointer_pressed(screen, p);
            c.ocr_press(screen, p);
            c.record_mut().press(screen, p);
        });
        self.as_mut().sync();
    }

    fn pointer_released(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        let (read, chosen) = controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pointer_released(screen, p);
            let chosen = c.record_mut().release(screen, p);
            (c.ocr_release(screen, p), chosen)
        });
        if chosen {
            self.as_mut().area_chosen();
        }
        if let Some((job, frame, region)) = read {
            self.as_mut().read_text(job, frame, region);
        }
        self.as_mut().sync();
    }

    /// Grab text: run Tesseract on a worker thread.
    fn read_text(self: Pin<&mut Self>, job: u32, frame: Frame, region: PxRect) {
        let ctx = context::get().clone();
        let languages = ctx.settings.get().text_colour.ocr_languages.clone();
        let thread = self.qt_thread();
        ctx.runtime.spawn_blocking(move || {
            let result = recap_ocr::recognise(&frame, region, &languages);
            let _ = thread.queue(move |mut o| {
                let result = match result {
                    Ok(r) => r,
                    Err(e) => {
                        eprintln!("recap: could not read text: {e}");
                        o.as_mut().toast(
                            QString::from(&format!("Could not read text: {e}")),
                            QString::from("warn"),
                            QString::from("error"),
                        );
                        recap_ocr::OcrResult::default()
                    }
                };
                if std::env::var_os("RECAP_DEBUG").is_some() {
                    eprintln!(
                        "recap: read {} lines: {:?}",
                        result.lines.len(),
                        result.text
                    );
                    for l in &result.lines {
                        eprintln!("recap:   {:?} {:?}", l.rect, l.text);
                    }
                }
                controller::with(|c| c.ocr_finished(job, result));
                o.sync();
            });
        });
    }

    fn ocr_new_area(mut self: Pin<&mut Self>) {
        controller::with(|c| c.ocr_new_area());
        self.as_mut().sync();
    }

    fn copy_text(self: Pin<&mut Self>, text: QString, one_line: bool) {
        let mut s = text.to_string();
        if one_line {
            s = s.split_whitespace().collect::<Vec<_>>().join(" ");
        }
        // Set while the overlay is still up: the clipboard needs a focused window.
        native::set_clipboard_text(&QString::from(&s));
        native::hold_clipboard();
        // Nothing is left on screen to show a toast on.
        println!("Text copied to clipboard");
        self.leave();
    }

    fn colour_format() -> ColourFormat {
        context::get().settings.get().text_colour.colour_format
    }

    fn pick_aim(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        let px = controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pixel(screen, p)
        });
        let aimed = px.map(|[r, g, b, _]| [r, g, b]);
        if aimed == self.aimed {
            return;
        }
        self.as_mut().rust_mut().aimed = aimed;
        let (hex, label) = aimed.map_or((String::new(), String::new()), |c| {
            (
                format_colour(c, ColourFormat::Hex),
                format_colour(c, Self::colour_format()),
            )
        });
        self.as_mut().rust_mut().pick_colour = QString::from(&hex);
        self.as_mut().pick_colour_changed();
        self.as_mut().rust_mut().pick_label = QString::from(&label);
        self.as_mut().pick_label_changed();
    }

    fn pick(mut self: Pin<&mut Self>) {
        let Some(c) = self.aimed else { return };
        {
            let mut r = self.as_mut().rust_mut();
            r.recent.insert(0, c);
            r.recent.truncate(8);
        }
        self.as_mut().copy_colour(c);
        self.as_mut().refresh_picks();
        self.leave();
    }

    fn copy_pick(mut self: Pin<&mut Self>, index: i32) {
        if let Some(c) = usize::try_from(index)
            .ok()
            .and_then(|i| self.recent.get(i).copied())
        {
            self.as_mut().copy_colour(c);
            self.leave();
        }
    }

    /// Set while the overlay is still up: the clipboard needs a focused window.
    fn copy_colour(self: Pin<&mut Self>, c: [u8; 3]) {
        let text = format_colour(c, Self::colour_format());
        native::set_clipboard_text(&QString::from(&text));
        native::hold_clipboard();
        // The overlay closes next, leaving nothing on screen to show a toast on.
        println!("Copied {text}");
    }

    fn refresh_picks(mut self: Pin<&mut Self>) {
        let format = Self::colour_format();
        let list = |f: &dyn Fn([u8; 3]) -> String, recent: &[[u8; 3]]| {
            let mut l = QList::<QString>::default();
            for c in recent {
                l.append(QString::from(&f(*c)));
            }
            QStringList::from(&l)
        };
        let recent = self.recent.clone();
        let picks = list(&|c| format_colour(c, ColourFormat::Hex), &recent);
        let labels = list(&|c| format_colour(c, format), &recent);
        self.as_mut().rust_mut().picks = picks;
        self.as_mut().picks_changed();
        self.as_mut().rust_mut().pick_labels = labels;
        self.as_mut().pick_labels_changed();
        if let Some(c) = self.aimed {
            self.as_mut().rust_mut().pick_label = QString::from(&format_colour(c, format));
            self.as_mut().pick_label_changed();
        }
    }

    fn select_full(mut self: Pin<&mut Self>, screen: i32) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        let chosen = controller::with(|c| {
            c.select_full(screen);
            c.record_mut().select_full(screen)
        });
        if chosen {
            self.as_mut().area_chosen();
        }
        self.as_mut().sync();
    }

    fn set_tool(mut self: Pin<&mut Self>, tool: QString) {
        if let Some(t) = Tool::from_id(&tool.to_string()) {
            controller::with(|c| c.annotate(|a| a.set_tool(t)));
            self.as_mut().sync();
        }
    }

    fn tool_key(mut self: Pin<&mut Self>, key: QString) -> bool {
        let key = key.to_string();
        let mut chars = key.chars();
        let (Some(k), None) = (chars.next(), chars.next()) else {
            return false;
        };
        let chosen = controller::with(|c| c.annotate(|a| a.key(k))).unwrap_or(false);
        if chosen {
            self.as_mut().sync();
        }
        chosen
    }

    fn set_colour(mut self: Pin<&mut Self>, colour: QString) {
        let Some(c) = Rgba::parse_hex(&colour.to_string()) else {
            return;
        };
        controller::with(|ctl| ctl.annotate(|a| a.set_colour(c)));
        self.as_mut().sync();
    }

    fn set_stroke_size(mut self: Pin<&mut Self>, size: i32) {
        let size = size as f64;
        if !STROKE_SIZES.contains(&size) {
            return;
        }
        controller::with(|c| c.annotate(|a| a.set_size(size)));
        self.as_mut().sync();
    }

    fn undo(mut self: Pin<&mut Self>) {
        controller::with(|c| c.annotate(|a| a.undo()));
        self.as_mut().sync();
    }

    fn redo(mut self: Pin<&mut Self>) {
        controller::with(|c| c.annotate(|a| a.redo()));
        self.as_mut().sync();
    }

    fn delete_selected(mut self: Pin<&mut Self>) -> bool {
        let removed = controller::with(|c| c.annotate(|a| a.delete_selected())).unwrap_or(false);
        self.as_mut().sync();
        removed
    }

    fn set_draft_text(self: Pin<&mut Self>, text: QString) {
        // Not drawn by the canvas (the editor shows it), so no redraw or sync.
        let text = text.to_string();
        controller::with(|c| {
            if let Some(a) = c.annotator()
                && a.text_draft().is_some_and(|t| t.text != text)
            {
                c.annotate(|a| a.set_text(&text));
            }
        });
    }

    fn commit_text(mut self: Pin<&mut Self>) {
        controller::with(|c| c.annotate(|a| a.commit_text()));
        self.as_mut().sync();
    }

    fn cancel_text(mut self: Pin<&mut Self>) {
        controller::with(|c| c.annotate(|a| a.cancel_text()));
        self.as_mut().sync();
    }

    /// With "Remember last used" on, the style in use becomes the next starting style.
    fn remember_style(style: Style) {
        let settings = &context::get().settings;
        let current = settings.get();
        if !current.annotation.remember_last_used {
            return;
        }
        let colour = style.colour.to_hex();
        let stroke = stroke_for(style.size);
        let tool = style.tool.to_kind().unwrap_or(current.annotation.tool);
        let a = &current.annotation;
        if a.tool == tool && a.colour == colour && a.stroke == stroke {
            return;
        }
        if let Err(e) = settings.update(|s| {
            s.annotation.tool = tool;
            s.annotation.colour = colour;
            s.annotation.stroke = stroke;
        }) {
            eprintln!(
                "recap: could not remember the annotation style: {}",
                e.message
            );
        }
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

    /// Copy and/or save the selection, close the overlay and hand the capture to Quick
    /// access (FEATURES › 02 › Actions).
    fn finish(mut self: Pin<&mut Self>, copy: bool, save: bool) {
        let Some(frame) = self.as_mut().flattened() else {
            return;
        };
        let size = frame.size().label();
        let settings = context::get().settings.get();
        let planned = naming::next_path(
            &settings.files.screenshots_path(),
            &settings.files.screenshot_pattern,
            naming::now_local(),
            "png",
        );

        // Save first: if it fails the overlay stays up and the error is shown on it.
        let mut saved = None;
        if save {
            let written = frame.to_png().map_err(|e| e.to_string()).and_then(|png| {
                fsutil::write_atomic(&planned, &png)
                    .map(|()| png.len() as u64)
                    .map_err(|e| e.to_string())
            });
            match written {
                Ok(bytes) => saved = Some(bytes),
                Err(e) => {
                    eprintln!("recap: could not save {}: {e}", planned.display());
                    self.as_mut().toast(
                        QString::from(&format!("Could not save: {e}")),
                        QString::from("warn"),
                        QString::from("error"),
                    );
                    return;
                }
            }
        }

        // The clipboard needs a recent input event of a focused window: set it while the
        // overlay is still up.
        if copy {
            if native::set_clipboard_image(&frame) {
                native::hold_clipboard();
            } else {
                self.as_mut().toast(
                    QString::from("Could not copy to the clipboard"),
                    QString::from("warn"),
                    QString::from("error"),
                );
                return;
            }
        }

        let message = match (copy, saved.is_some()) {
            (true, true) => format!(
                "Copied {size} · saved to {}",
                naming::contract_tilde(&planned)
            ),
            (true, false) => format!("Copied {size} to clipboard"),
            _ => format!("Saved to {}", naming::contract_tilde(&planned)),
        };
        println!("{message}");

        let name = planned
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_else(|| "Screenshot.png".into());
        let frame = Arc::new(frame);
        let capture = Capture::Image {
            path: saved.map(|_| planned.clone()),
            frame: frame.clone(),
        };
        let card = controller::with(|c| {
            let screen = c.active_screen().unwrap_or(c.menu_screen());
            c.close();
            if !settings.quick_access.show_after_capture {
                return None;
            }
            let (id, pushed_out) = c.add_capture(capture, name.clone(), planned.clone(), screen);
            crate::bridge::quick_access::discard_files(&pushed_out);
            if let Some(bytes) = saved {
                c.quick_mut(|q| q.mark_saved(id, planned.clone(), bytes));
            }
            c.push_quick_toast(message, if copy { "check" } else { "save" });
            native::set_cards_shown(true);
            Some(id)
        });
        // Captures that were only copied are kept only if Settings says so.
        if saved.is_some() || settings.history.keep_copied {
            self.as_mut()
                .add_to_history(frame, saved.map(|b| (planned, b)), name, card);
        }
        self.as_mut().sync();
        self.exit_when_idle(0);
    }

    /// Add a finished screenshot to History and link its Quick access card to the entry.
    fn add_to_history(
        self: Pin<&mut Self>,
        frame: Arc<Frame>,
        saved: Option<(PathBuf, u64)>,
        name: String,
        card: Option<CardId>,
    ) {
        let thread = self.qt_thread();
        crate::history_jobs::add_screenshot(frame, saved, name, move |entry| {
            if let Some(card) = card {
                let _ = thread.queue(move |_| {
                    controller::with(|c| c.quick_mut(|q| q.set_history_id(card, entry)));
                });
            }
        });
    }

    /// The overlay closed. The daemon stays; a dev run (`--grab`) ends once the overlay is
    /// closed, Quick access is empty and the clipboard is no longer ours.
    fn exit_when_idle(self: Pin<&mut Self>, code: i32) {
        if code == 0 || crate::bridge::daemon::is_resident() {
            native::quit_when_idle();
        } else {
            native::quit_application(code);
        }
    }

    fn pin(mut self: Pin<&mut Self>) {
        let Some((screen, sel)) = controller::with(|c| c.chosen()) else {
            return;
        };
        let Some(frame) = self.as_mut().flattened() else {
            return;
        };
        let scale = controller::with(|c| c.scale(screen));
        let frame = Arc::new(frame);
        crate::bridge::windows::open_pin(crate::pins::Pin {
            frame: frame.clone(),
            screen,
            x: sel.x as f64 / scale,
            y: sel.y as f64 / scale,
            width: sel.width as f64 / scale,
            height: sel.height as f64 / scale,
        });
        controller::with(|c| c.close());
        // Pinned captures count as captures that were not saved (FEATURES › 08 › What is kept).
        let settings = context::get().settings.get();
        if settings.history.keep_copied {
            let name = naming::next_path(
                &settings.files.screenshots_path(),
                &settings.files.screenshot_pattern,
                naming::now_local(),
                "png",
            )
            .file_name()
            .map(|n| n.to_string_lossy().into_owned())
            .unwrap_or_else(|| "Screenshot.png".into());
            self.as_mut().add_to_history(frame, None, name, None);
        }
        self.as_mut().sync();
        self.exit_when_idle(0);
    }

    fn device_point(c: &controller::AppController, screen: usize, x: f64, y: f64) -> PxPoint {
        let s = if c.state() == OverlayState::Record {
            c.record_scale(screen)
        } else {
            c.scale(screen)
        };
        PxPoint::new((x * s).round() as i32, (y * s).round() as i32)
    }

    /// Copy the controller's state into the properties, notifying only what changed.
    fn sync(mut self: Pin<&mut Self>) {
        self.publish_tray();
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
            annotation_rev: i32,
            style: Style,
            can_undo: bool,
            can_redo: bool,
            shape_selected: bool,
            /// Position, font px (logical) and colour of the text being typed.
            text: Option<(QPointF, f64, String)>,
        }

        let v = controller::with(|c| {
            let annotator = c.annotator();
            let text = annotator.and_then(|a| {
                let t = a.text_draft()?;
                let scale = c.scale(c.active_screen()?);
                Some((
                    QPointF::new(t.at.x / scale, t.at.y / scale),
                    t.font_px() / scale,
                    t.colour.to_hex(),
                ))
            });
            let recording = c.state() == OverlayState::Record;
            // While recording, the area and hover come from the recording session.
            let sel = |i: usize| {
                if recording {
                    c.record().select(i)
                } else {
                    c.select(i)
                }
            };
            let scale = |i: usize| {
                if recording {
                    c.record_scale(i)
                } else {
                    c.scale(i)
                }
            };
            let active = if recording {
                c.record().active_screen()
            } else {
                c.active_screen()
            };
            let pointer = c.pointer_screen();
            let (phase, selection, size_label, dragging) = active
                .and_then(|i| Some((i, sel(i)?)))
                .and_then(|(i, s)| {
                    // A chosen recording area is the region, not the drag.
                    let r = if recording {
                        c.record().region.map(|(_, r)| r).or(s.selection())?
                    } else {
                        s.selection()?
                    };
                    let phase = if s.phase() == Phase::Edit {
                        "edit"
                    } else {
                        "select"
                    };
                    Some((
                        phase,
                        to_logical(r, scale(i)),
                        r.size().label(),
                        s.is_dragging(),
                    ))
                })
                .unwrap_or(("select", QRectF::default(), String::new(), false));
            let (hover_rect, hover_label, cursor) = pointer
                .and_then(|i| Some((i, sel(i)?)))
                .map(|(i, s)| {
                    let cursor = if c.state() == OverlayState::Screenshot {
                        qt_cursor(c.cursor(i))
                    } else {
                        0
                    };
                    match s.hovered_window() {
                        Some(w) if active.is_none() => (
                            to_logical(w.rect, scale(i)),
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
                annotation_rev: c.annotation_rev() as i32,
                style: c.style(),
                can_undo: annotator.is_some_and(|a| a.can_undo()),
                can_redo: annotator.is_some_and(|a| a.can_redo()),
                shape_selected: annotator.is_some_and(|a| a.selected().is_some()),
                text,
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

        set!(annotation_rev, v.annotation_rev, annotation_rev_changed);
        set!(tool, QString::from(v.style.tool.id()), tool_changed);
        set!(
            colour,
            QString::from(&v.style.colour.to_hex()),
            colour_changed
        );
        set!(stroke_size, v.style.size as i32, stroke_size_changed);
        set!(can_undo, v.can_undo, can_undo_changed);
        set!(can_redo, v.can_redo, can_redo_changed);
        set!(shape_selected, v.shape_selected, shape_selected_changed);
        if let Some((pos, px, colour)) = &v.text {
            set!(text_pos, pos.clone(), text_pos_changed);
            set!(text_font_px, *px, text_font_px_changed);
            set!(text_colour, QString::from(colour), text_colour_changed);
        }
        // Last, so the editor is placed before it shows.
        set!(text_editing, v.text.is_some(), text_editing_changed);
        if self.state.to_string() == "screenshot" {
            Self::remember_style(v.style);
        }

        // Recording.
        let rec_phase = controller::with(|c| {
            if c.state() == OverlayState::Record {
                c.record().phase.id()
            } else {
                ""
            }
        });
        set!(rec_phase, QString::from(rec_phase), rec_phase_changed);
        let countdown = context::get().settings.get().recording.countdown;
        set!(rec_countdown, countdown, rec_countdown_changed);

        let guides = context::get().settings.get().capture.crosshair_guides;
        set!(crosshair_guides, guides, crosshair_guides_changed);

        // Grab text.
        struct Ocr {
            screen: i32,
            rect: QRectF,
            size_label: String,
            state: &'static str,
            text: String,
            words: i32,
            lines: i32,
            language: String,
            boxes: Vec<QRectF>,
        }
        let o = controller::with(|c| {
            let sel = c.ocr();
            let scale = c.scale(sel.screen);
            let result = sel.result.as_ref();
            Ocr {
                screen: sel.screen as i32,
                rect: sel.rect.map_or(QRectF::default(), |r| to_logical(r, scale)),
                size_label: sel.rect.map(|r| r.size().label()).unwrap_or_default(),
                state: match (&sel.rect, sel.is_dragging(), sel.busy, result) {
                    (None, ..) => "",
                    (_, true, ..) => "dragging",
                    (_, _, true, _) => "scanning",
                    (_, _, _, Some(_)) => "done",
                    _ => "",
                },
                text: result.map(|r| r.text.clone()).unwrap_or_default(),
                words: result.map_or(0, |r| r.words as i32),
                lines: result.map_or(0, |r| r.lines.len() as i32),
                language: result.map(|r| r.language.clone()).unwrap_or_default(),
                boxes: result.map_or(Vec::new(), |r| {
                    r.lines.iter().map(|l| to_logical(l.rect, scale)).collect()
                }),
            }
        });
        set!(ocr_screen, o.screen, ocr_screen_changed);
        set!(ocr_rect, o.rect, ocr_rect_changed);
        set!(
            ocr_size_label,
            QString::from(&o.size_label),
            ocr_size_label_changed
        );
        set!(ocr_state, QString::from(o.state), ocr_state_changed);
        set!(ocr_text, QString::from(&o.text), ocr_text_changed);
        set!(ocr_words, o.words, ocr_words_changed);
        set!(ocr_line_count, o.lines, ocr_line_count_changed);
        set!(
            ocr_language,
            QString::from(&o.language),
            ocr_language_changed
        );
        let mut boxes = QList::<QRectF>::default();
        for b in &o.boxes {
            boxes.append(b.clone());
        }
        set!(ocr_boxes, boxes, ocr_boxes_changed);
    }
}
