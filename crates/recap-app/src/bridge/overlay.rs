//! `Overlay` QML singleton: shows the [`AppController`](crate::controller) state to the
//! overlay windows (Capture menu, capture tool) and forwards their input.
//!
//! QML works in logical pixels of each screen; the controller in device pixels. This is the
//! only place that converts (architecture §07).

use std::pin::Pin;
use std::sync::Arc;
use std::time::{Duration, Instant};

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{QList, QPointF, QRectF, QString, QStringList};
use recap_annotate::{Annotator, Style};
use recap_capture::screencast::{CastOptions, Crop, Screencast};
use recap_capture::{CaptureError, WindowInfo};
use recap_core::colour::format_colour;
use recap_core::selection::Phase;
use recap_core::settings::ColourFormat;
use recap_core::{Capture, Frame, FrozenDesktop, PxPoint, PxRect, PxSize, naming};
use recap_media::{RecordConfig, Recorded, Recorder};

use crate::bridge::annotation_host::{self, AnnotationHost};
use crate::bridge::native::JobGuard;
use crate::bridge::{native, qs, qt_cursor};
use crate::captures::{self, Toast};
use crate::command::Mode;
use crate::context;
use crate::controller::{self, EscapeOutcome, OverlayState};
use crate::recording::RecordSession;
use crate::scroll_worker::Finish;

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
        /// Translucent parts of the overlay show the live screen. False on X11 without a
        /// compositing manager: then the area is chosen on the frozen screen and the recording
        /// overlay is cut down to what it draws (set_shape).
        #[qproperty(bool, see_through, READ, NOTIFY)]
        // --- Scrolling capture
        /// `starting`, `select`, `capturing` or `finishing`; empty outside scrolling capture.
        #[qproperty(QString, scroll_phase, READ, NOTIFY)]
        /// Size of the image so far, device px.
        #[qproperty(i32, scroll_width, READ, NOTIFY)]
        #[qproperty(i32, scroll_height, READ, NOTIFY)]
        /// Fixed header rows at the top of the region (kept once), logical px.
        #[qproperty(f64, scroll_header, READ, NOTIFY)]
        /// The page has moved since the capture began.
        #[qproperty(bool, scroll_moved, READ, NOTIFY)]
        /// There is a gap (parts not joined to the one being kept).
        #[qproperty(bool, scroll_gap, READ, NOTIFY)]
        #[qproperty(bool, scroll_auto, READ, NOTIFY)]
        /// Auto-scroll can turn the wheel here.
        #[qproperty(bool, scroll_can_auto, READ, NOTIFY)]
        /// Auto-scroll reached the end of the page.
        #[qproperty(bool, scroll_ended, READ, NOTIFY)]
        /// The image reached the size limit.
        #[qproperty(bool, scroll_limited, READ, NOTIFY)]
        /// Bumped with each new preview (`ScrollPreview.revision`); its size in px.
        #[qproperty(i32, scroll_preview_rev, READ, NOTIFY)]
        #[qproperty(i32, scroll_preview_width, READ, NOTIFY)]
        #[qproperty(i32, scroll_preview_height, READ, NOTIFY)]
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

        /// `Enter` and Done: the action chosen in Settings (copy by default).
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

        /// Recording, scrolling capture: whether `screen` is shared (only shared screens
        /// can be used).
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
        /// X11 without a compositing manager: draw only `rects` of the window (JSON
        /// `[[x, y, w, h], …]`, logical px); `[]`: all of it.
        #[qinvokable]
        fn set_shape(self: &Overlay, object_name: &QString, rects: &QString);
        /// Keyboard for the window: 0 none, 1 exclusive, 2 after a click.
        #[qinvokable]
        fn set_keyboard_mode(self: &Overlay, object_name: &QString, mode: i32);

        /// Capture tool, `Ctrl+L`: scroll the chosen region (FEATURES › 09 › Starting).
        #[qinvokable]
        fn scroll_from_tool(self: Pin<&mut Overlay>);
        /// Auto-scroll, or Stop.
        #[qinvokable]
        fn scroll_toggle_auto(self: Pin<&mut Overlay>);
        /// Start over from what the region shows now.
        #[qinvokable]
        fn scroll_restart(self: Pin<&mut Overlay>);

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
    see_through: bool,
    /// The live screens while recording, and the recording itself.
    cast: Option<Arc<dyn Screencast>>,
    recorder: Option<Recorder>,
    /// The recorder is being started (it waits for the first frame).
    rec_starting: bool,
    /// Recent picks, newest first (at most 8).
    recent: Vec<[u8; 3]>,
    scroll_phase: QString,
    scroll_width: i32,
    scroll_height: i32,
    scroll_header: f64,
    scroll_moved: bool,
    scroll_gap: bool,
    scroll_auto: bool,
    scroll_can_auto: bool,
    scroll_ended: bool,
    scroll_limited: bool,
    scroll_preview_rev: i32,
    scroll_preview_width: i32,
    scroll_preview_height: i32,
    /// Scrolling capture: the stitching thread.
    stitching: Option<crate::scroll_worker::ScrollWorker>,
    /// Bumped per stitching thread, so updates from one that was stopped are dropped.
    stitch_gen: u32,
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
            tool: QString::from(Style::default().tool.id()),
            colour: QString::from(&Style::default().colour.to_hex()),
            stroke_size: Style::default().size as i32,
            can_undo: false,
            can_redo: false,
            shape_selected: false,
            text_editing: false,
            text_pos: QPointF::default(),
            text_font_px: 16.0,
            text_colour: QString::from(&Style::default().colour.to_hex()),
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
            see_through: true,
            cast: None,
            recorder: None,
            rec_starting: false,
            scroll_phase: QString::default(),
            scroll_width: 0,
            scroll_height: 0,
            scroll_header: 0.0,
            scroll_moved: false,
            scroll_gap: false,
            scroll_auto: false,
            scroll_can_auto: false,
            scroll_ended: false,
            scroll_limited: false,
            scroll_preview_rev: 0,
            scroll_preview_width: 0,
            scroll_preview_height: 0,
            stitching: None,
            stitch_gen: 0,
        }
    }
}

/// Set a property of `$this` and notify, if the value changed.
macro_rules! set {
    ($this:ident, $field:ident, $value:expr, $notify:ident) => {{
        let value = $value;
        if $this.$field != value {
            $this.as_mut().rust_mut().$field = value;
            $this.as_mut().$notify();
        }
    }};
}

#[path = "overlay_scroll.rs"]
mod scroll;

/// `Qt::CursorShape` values.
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
    /// The desktop's windows, placed on the frozen screens in global device pixels.
    /// Snapping is optional: any failure only turns it off.
    fn desktop_windows(
        listing: Option<Listing>,
        screens: &[recap_capture::ScreenLayout],
        frozen: &Result<FrozenDesktop, CaptureError>,
    ) -> Vec<WindowInfo> {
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
        // Whether to choose the recording area over the live screen or the frozen one.
        let see_through = native::see_through();
        if self.see_through != see_through {
            self.as_mut().rust_mut().see_through = see_through;
            self.as_mut().see_through_changed();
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
            let (result, own) = match ctx.capture.freeze(&screens) {
                Ok(f) => (Ok(f.desktop), f.windows),
                Err(e) => (Err(e), Vec::new()),
            };
            let windows = match snapping {
                false => Vec::new(),
                true if ctx.capture.lists_windows() => own,
                true => Self::desktop_windows(listing, &screens, &result),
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
        let style = annotation_host::style_from_settings(&context::get().settings.get().annotation);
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
            } else if mode == Mode::Scroll {
                self.as_mut().start_scroll_cast();
            }
        }
    }

    fn prepare_window(&self, object_name: &QString) -> bool {
        // The screen with the menu takes the keyboard when it shows (set_keyboard).
        native::setup_layer_fullscreen(object_name, false, false)
    }

    fn set_keyboard(&self, object_name: &QString, keyboard: bool) {
        native::set_layer_keyboard(object_name, keyboard);
    }

    fn open_editor(mut self: Pin<&mut Self>) {
        if controller::with(|c| c.state() == OverlayState::Scroll) {
            return self.finish_scroll(Finish::Editor);
        }
        let Some(frame) = self.as_mut().flattened() else {
            return;
        };
        edit(frame);
        self.close();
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

    fn error(mut self: Pin<&mut Self>, text: &str) {
        eprintln!("recap: {text}");
        self.as_mut().toast(qs(text), qs("warn"), qs("error"));
    }

    /// Record was chosen: ask for the live screens (the portal may show its dialog; the
    /// overlay stays hidden meanwhile).
    fn start_cast(self: Pin<&mut Self>) {
        self.open_cast(
            CastOptions::RECORD,
            || {
                controller::with(|c| {
                    c.record()
                        .is_some_and(|r| r.phase == crate::recording::RecPhase::Starting)
                })
            },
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

    /// Ask for the live screens and wait for them to report their size (the first frames).
    /// Back on the GUI thread, if `wanted()` still holds: the cast is kept and `ready` gets
    /// the screens' sizes, or `failed` leaves the session and says what to show.
    fn open_cast(
        self: Pin<&mut Self>,
        options: CastOptions,
        wanted: fn() -> bool,
        ready: fn(Pin<&mut Self>, &[Option<PxSize>]),
        failed: fn(CaptureError) -> String,
    ) {
        let ctx = context::get().clone();
        let screens = native::screens();
        let count = screens.len();
        let thread = self.qt_thread();
        ctx.runtime.spawn_blocking({
            let ctx = ctx.clone();
            move || {
                let result = ctx.capture.screencast(&screens, options).inspect(|cast| {
                    let deadline = Instant::now() + Duration::from_secs(3);
                    while cast.sizes().iter().all(Option::is_none) && Instant::now() < deadline {
                        std::thread::sleep(Duration::from_millis(20));
                    }
                });
                let _ = thread.queue(move |mut o| {
                    if !wanted() {
                        return;
                    }
                    match result {
                        Ok(cast) => {
                            let mut sizes = cast.sizes();
                            sizes.resize(count, None);
                            o.as_mut().rust_mut().cast = Some(Arc::from(cast));
                            ready(o, &sizes);
                        }
                        Err(e) => {
                            let text = failed(e);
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
        self.as_mut().rust_mut().stitching = None;
    }

    fn is_shared(&self, screen: i32) -> bool {
        screen_index(screen)
            .is_some_and(|s| controller::with(|c| c.live().is_some_and(|(l, _)| l.is_shared(s))))
    }

    /// An area was chosen: the countdown runs in QML, or recording starts now.
    fn area_chosen(self: Pin<&mut Self>) {
        if !context::get().settings.get().recording.countdown {
            self.record_begin();
        }
    }

    fn record_begin(mut self: Pin<&mut Self>) {
        let region = controller::with(|c| {
            c.record()
                .filter(|r| r.phase == crate::recording::RecPhase::Countdown)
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
                    c.record()
                        .is_some_and(|r| r.phase == crate::recording::RecPhase::Countdown)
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
                                r.phase = crate::recording::RecPhase::Live;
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
        self.as_mut().toast(qs(text), qs(icon), qs("ok"));
        self.as_mut().record_tick();
    }

    fn record_restart(mut self: Pin<&mut Self>) {
        let Some(mut r) = self.as_mut().rust_mut().recorder.take() else {
            return;
        };
        match r.restart() {
            Ok(()) => {
                self.as_mut().rust_mut().recorder = Some(r);
                controller::with(|c| {
                    if let Some(r) = c.record_mut() {
                        r.phase = crate::recording::RecPhase::Live;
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
    fn throw_away_recording(mut self: Pin<&mut Self>) {
        if let Some(r) = self.as_mut().rust_mut().recorder.take() {
            r.discard();
        }
        if let Some(cast) = &self.cast {
            cast.set_crop(None);
        }
        self.as_mut()
            .toast(qs("Recording discarded"), qs("trash"), qs("ok"));
    }

    fn record_discard(mut self: Pin<&mut Self>) {
        let recording = controller::with(|c| c.record().is_some_and(|r| r.phase.is_recording()));
        if recording {
            controller::with(|c| c.record_mut().map(RecordSession::reselect));
            self.as_mut().throw_away_recording();
            self.as_mut().sync();
        }
    }

    fn record_stop(mut self: Pin<&mut Self>) {
        let Some(r) = self.as_mut().rust_mut().recorder.take() else {
            return;
        };
        let screen = controller::with(|c| {
            let r = c.record_mut()?;
            r.phase = crate::recording::RecPhase::Saving;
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
    fn recording_saved(self: Pin<&mut Self>, done: Recorded, screen: usize) {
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
    fn publish_tray(&self) {
        let phase = controller::with(|c| c.record().map(|r| r.phase));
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

    fn set_input_region(&self, object_name: &QString, x: f64, y: f64, w: f64, h: f64) {
        native::set_input_region(
            object_name,
            x.floor() as i32,
            y.floor() as i32,
            w.ceil() as i32,
            h.ceil() as i32,
        );
    }

    fn set_shape(&self, object_name: &QString, rects: &QString) {
        native::set_window_shape(object_name, rects);
    }

    fn set_keyboard_mode(&self, object_name: &QString, mode: i32) {
        native::set_layer_keyboard_mode(object_name, mode);
    }

    fn leave(self: Pin<&mut Self>) {
        self.close();
    }

    /// Close the overlay and unfreeze the screens.
    fn close(mut self: Pin<&mut Self>) {
        controller::with(|c| c.close());
        self.as_mut().end_cast();
        self.as_mut().sync();
        self.exit_when_idle(0);
    }

    fn say(self: Pin<&mut Self>, t: Toast) {
        self.toast(
            QString::from(&t.text),
            QString::from(t.icon),
            QString::from(t.tone),
        );
    }

    fn escape(mut self: Pin<&mut Self>) {
        match controller::with(|c| c.escape()) {
            EscapeOutcome::Discard => self.as_mut().throw_away_recording(),
            // Recording or scrolling capture: the area is chosen again on the whole screens.
            EscapeOutcome::ReselectRegion => self.as_mut().stop_stitching(),
            EscapeOutcome::Cancelled => {
                // "Cancelled — screens unfrozen": nothing is left on screen to show it.
                println!("Cancelled — screens unfrozen");
                return self.close();
            }
            EscapeOutcome::Refreeze => return self.refreeze(),
            _ => {}
        }
        self.sync();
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
            if let Some(r) = c.record_mut() {
                r.motion(screen, p);
            }
            if let Some(s) = c.scroll_mut() {
                s.motion(screen, p);
            }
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
            if let Some(r) = c.record_mut() {
                r.press(screen, p);
            }
            if let Some(s) = c.scroll_mut() {
                s.press(screen, p);
            }
        });
        self.as_mut().sync();
    }

    fn pointer_released(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        let (read, chosen, scroll) = controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pointer_released(screen, p);
            let chosen = c.record_mut().is_some_and(|r| r.release(screen, p));
            let scroll = c.scroll_mut().map(|s| s.release(screen, p));
            (c.ocr_release(screen, p), chosen, scroll)
        });
        if chosen {
            self.as_mut().area_chosen();
        }
        if let Some(released) = scroll {
            self.as_mut().scroll_released(released);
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
        captures::copy_text(&s);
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
        captures::copy_text(&text);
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
            c.record_mut().is_some_and(|r| r.select_full(screen))
        });
        if chosen {
            self.as_mut().area_chosen();
        }
        self.as_mut().sync();
    }

    // ----- annotations: the shared controls (see `annotation_host`) ---------------------

    fn set_tool(self: Pin<&mut Self>, tool: QString) {
        annotation_host::set_tool(self, &tool);
    }

    fn tool_key(self: Pin<&mut Self>, key: QString) -> bool {
        annotation_host::tool_key(self, &key)
    }

    fn set_colour(self: Pin<&mut Self>, colour: QString) {
        annotation_host::set_colour(self, &colour);
    }

    fn set_stroke_size(self: Pin<&mut Self>, size: i32) {
        annotation_host::set_stroke_size(self, size);
    }

    fn undo(self: Pin<&mut Self>) {
        annotation_host::undo(self);
    }

    fn redo(self: Pin<&mut Self>) {
        annotation_host::redo(self);
    }

    fn delete_selected(self: Pin<&mut Self>) -> bool {
        annotation_host::delete_selected(self)
    }

    fn set_draft_text(self: Pin<&mut Self>, text: QString) {
        annotation_host::set_draft_text(self, &text);
    }

    fn commit_text(self: Pin<&mut Self>) {
        annotation_host::commit_text(self);
    }

    fn cancel_text(self: Pin<&mut Self>) {
        annotation_host::cancel_text(self);
    }

    fn confirm(self: Pin<&mut Self>) {
        let (copy, save) = context::get()
            .settings
            .get()
            .capture
            .enter_action
            .copy_save();
        self.finish(copy, save);
    }

    fn copy(self: Pin<&mut Self>) {
        self.finish(true, false);
    }

    fn save(self: Pin<&mut Self>) {
        self.finish(false, true);
    }

    /// Copy and/or save the selection (or the scrolling capture's image), close the overlay
    /// and hand the capture to Quick access (FEATURES › 02 › Actions).
    fn finish(mut self: Pin<&mut Self>, copy: bool, save: bool) {
        if controller::with(|c| c.state() == OverlayState::Scroll) {
            return self.finish_scroll(Finish::Export { copy, save });
        }
        let Some(frame) = self.as_mut().flattened() else {
            return;
        };
        let screen = controller::with(|c| c.active_screen().unwrap_or(c.menu_screen()));
        match export(frame, copy, save, screen, None) {
            Ok(()) => self.close(),
            Err(t) => self.say(t),
        }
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
        // Pinned captures count as captures that were not saved (FEATURES › 08 › What is kept).
        let name = captures::file_name(&captures::next_screenshot_path());
        captures::keep_screenshot(frame, None, name, None);
        self.close();
    }

    fn device_point(c: &controller::AppController, screen: usize, x: f64, y: f64) -> PxPoint {
        let s = c.live_scale(screen);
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
            // On the live screens (recording, scrolling capture), the area and hover come
            // from that session.
            let live = c.live();
            let sel = |i: usize| match live {
                Some((l, _)) => l.select(i),
                None => c.select(i),
            };
            let scale = |i: usize| c.live_scale(i);
            let active = match live {
                Some(_) => c.live_active_screen(),
                None => c.active_screen(),
            };
            let pointer = c.pointer_screen();
            let (phase, selection, size_label, dragging) = active
                .and_then(|i| Some((i, sel(i)?)))
                .and_then(|(i, s)| {
                    // A chosen area on the live screens is the region, not the drag.
                    let r = match live {
                        Some((_, region)) => region.map(|(_, r)| r).or(s.selection())?,
                        None => s.selection()?,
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

        set!(self, state, QString::from(v.state), state_changed);
        set!(self, generation, v.generation, generation_changed);
        set!(self, menu_screen, v.menu_screen, menu_screen_changed);
        set!(self, focus_screen, v.focus_screen, focus_screen_changed);
        set!(
            self,
            pointer_screen,
            v.pointer_screen,
            pointer_screen_changed
        );
        set!(self, active_screen, v.active_screen, active_screen_changed);
        set!(self, phase, QString::from(v.phase), phase_changed);
        set!(self, selection, v.selection, selection_changed);
        set!(
            self,
            size_label,
            QString::from(&v.size_label),
            size_label_changed
        );
        set!(self, hover_rect, v.hover_rect, hover_rect_changed);
        set!(
            self,
            hover_label,
            QString::from(&v.hover_label),
            hover_label_changed
        );
        set!(self, dragging, v.dragging, dragging_changed);
        set!(self, cursor, v.cursor, cursor_changed);
        set!(self, can_snap, v.can_snap, can_snap_changed);

        set!(
            self,
            annotation_rev,
            v.annotation_rev,
            annotation_rev_changed
        );
        set!(self, tool, QString::from(v.style.tool.id()), tool_changed);
        set!(
            self,
            colour,
            QString::from(&v.style.colour.to_hex()),
            colour_changed
        );
        set!(self, stroke_size, v.style.size as i32, stroke_size_changed);
        set!(self, can_undo, v.can_undo, can_undo_changed);
        set!(self, can_redo, v.can_redo, can_redo_changed);
        set!(
            self,
            shape_selected,
            v.shape_selected,
            shape_selected_changed
        );
        if let Some((pos, px, colour)) = &v.text {
            set!(self, text_pos, pos.clone(), text_pos_changed);
            set!(self, text_font_px, *px, text_font_px_changed);
            set!(
                self,
                text_colour,
                QString::from(colour),
                text_colour_changed
            );
        }
        // Last, so the editor is placed before it shows.
        set!(self, text_editing, v.text.is_some(), text_editing_changed);
        if self.state.to_string() == "screenshot" {
            annotation_host::remember_style(v.style);
        }

        self.as_mut().sync_scroll();

        // Recording.
        let rec_phase = controller::with(|c| c.record().map_or("", |r| r.phase.id()));
        set!(self, rec_phase, QString::from(rec_phase), rec_phase_changed);
        let countdown = context::get().settings.get().recording.countdown;
        set!(self, rec_countdown, countdown, rec_countdown_changed);

        let guides = context::get().settings.get().capture.crosshair_guides;
        set!(self, crosshair_guides, guides, crosshair_guides_changed);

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
            // Outside Grab text: nothing to show.
            let none = controller::OcrSelect::default();
            let sel = c.ocr().unwrap_or(&none);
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
        set!(self, ocr_screen, o.screen, ocr_screen_changed);
        set!(self, ocr_rect, o.rect, ocr_rect_changed);
        set!(
            self,
            ocr_size_label,
            QString::from(&o.size_label),
            ocr_size_label_changed
        );
        set!(self, ocr_state, QString::from(o.state), ocr_state_changed);
        set!(self, ocr_text, QString::from(&o.text), ocr_text_changed);
        set!(self, ocr_words, o.words, ocr_words_changed);
        set!(self, ocr_line_count, o.lines, ocr_line_count_changed);
        set!(
            self,
            ocr_language,
            QString::from(&o.language),
            ocr_language_changed
        );
        let mut boxes = QList::<QRectF>::default();
        for b in &o.boxes {
            boxes.append(b.clone());
        }
        set!(self, ocr_boxes, boxes, ocr_boxes_changed);
    }
}

impl AnnotationHost for qobject::Overlay {
    fn edit<R>(mut self: Pin<&mut Self>, f: impl FnOnce(&mut Annotator) -> R) -> Option<R> {
        let r = controller::with(|c| c.annotate(f))?;
        self.as_mut().sync();
        Some(r)
    }

    fn edit_quietly(self: Pin<&mut Self>, f: impl FnOnce(&mut Annotator)) {
        controller::with(|c| c.annotate(f));
    }
}

/// Copy and/or save `frame` and hand it to Quick access, its toast on `screen` (with `note`
/// added). `Err`: what went wrong, with nothing handed on.
fn export(
    frame: Frame,
    copy: bool,
    save: bool,
    screen: usize,
    note: Option<&str>,
) -> Result<(), Toast> {
    let planned = captures::next_screenshot_path();
    // Save first: if it fails the overlay stays up and the error is shown on it.
    let saved = save
        .then(|| captures::write(&planned, frame.to_png()))
        .transpose()?;
    // The clipboard needs a recent input event of a focused window: set it while the
    // overlay is still up.
    if copy {
        captures::copy_image(&frame)?;
    }
    let mut toast = captures::done(copy, saved.is_some(), &frame.size().label(), &planned);
    if let Some(note) = note {
        toast.text = format!("{} · {}", toast.text, note.to_lowercase());
    }
    captures::screenshot_finished(Arc::new(frame), planned, saved, Some(toast), screen);
    Ok(())
}

/// Open `frame` in the editor, named like the next screenshot.
fn edit(frame: Frame) {
    crate::bridge::windows::open_editor(crate::bridge::windows::EditorInput {
        frame: Arc::new(frame),
        name: captures::file_name(&captures::next_screenshot_path()),
    });
}
