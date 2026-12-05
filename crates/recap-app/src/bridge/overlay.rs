//! `Overlay` QML singleton: shows the [`AppController`](crate::controller) state to the
//! overlay windows (Capture menu, capture tool) and forwards their input.
//!
//! QML works in logical pixels of each screen; the controller in device pixels. This is the
//! only place that converts (architecture §07).

use std::path::PathBuf;
use std::pin::Pin;
use std::sync::Arc;

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::{QList, QPointF, QRectF, QString, QStringList};
use recap_annotate::{Rgba, STROKE_SIZES, Style, Tool};
use recap_capture::{CaptureError, WindowInfo};
use recap_core::colour::format_colour;
use recap_core::quick_access::CardId;
use recap_core::selection::{CursorHint, Phase};
use recap_core::settings::{AnnotationDefaults, ColourFormat, EnterAction, Stroke};
use recap_core::{Capture, Frame, FrozenDesktop, PxPoint, PxRect, fsutil, naming};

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
        let style = style_from_settings(&context::get().settings.get().annotation);
        let chosen = controller::with(|c| {
            if mode == Mode::Screenshot {
                c.set_style(style);
            }
            c.choose_mode(mode)
        });
        if chosen {
            self.as_mut().sync();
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

    fn leave(mut self: Pin<&mut Self>) {
        controller::with(|c| c.close());
        self.as_mut().sync();
        self.exit_when_idle(0);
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

    fn pointer_moved(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64, shift: bool) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pointer_moved(screen, p, shift);
            c.ocr_motion(screen, p);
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
        });
        self.as_mut().sync();
    }

    fn pointer_released(mut self: Pin<&mut Self>, screen: i32, x: f64, y: f64) {
        let Some(screen) = screen_index(screen) else {
            return;
        };
        let read = controller::with(|c| {
            let p = Self::device_point(c, screen, x, y);
            c.pointer_released(screen, p);
            c.ocr_release(screen, p)
        });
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

    fn copy_text(mut self: Pin<&mut Self>, text: QString, one_line: bool) {
        let mut s = text.to_string();
        if one_line {
            s = s.split_whitespace().collect::<Vec<_>>().join(" ");
        }
        native::set_clipboard_text(&QString::from(&s));
        native::hold_clipboard();
        self.as_mut().toast(
            QString::from("Text copied to clipboard"),
            QString::from("copy"),
            QString::from("ok"),
        );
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
        self.refresh_picks();
    }

    fn copy_pick(mut self: Pin<&mut Self>, index: i32) {
        if let Some(c) = usize::try_from(index)
            .ok()
            .and_then(|i| self.recent.get(i).copied())
        {
            self.as_mut().copy_colour(c);
        }
    }

    fn copy_colour(mut self: Pin<&mut Self>, c: [u8; 3]) {
        let text = format_colour(c, Self::colour_format());
        native::set_clipboard_text(&QString::from(&text));
        native::hold_clipboard();
        self.as_mut().toast(
            QString::from(&format!("Copied {text}")),
            QString::from("copy"),
            QString::from("ok"),
        );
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
        controller::with(|c| c.select_full(screen));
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

    /// Recap has no resident daemon yet (milestone 10): the process ends once the overlay
    /// is closed, Quick access is empty and the clipboard is no longer ours.
    fn exit_when_idle(self: Pin<&mut Self>, code: i32) {
        if code == 0 {
            native::quit_when_idle();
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
                        qt_cursor(c.cursor(i))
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
