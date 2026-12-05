//! `EditorSession`: one Image editor window's state (FEATURES › 03, architecture §05 ›
//! Window sessions). It is also the window's canvas item: it draws the Beautify frame, the
//! image and its annotations at the current zoom, and takes the pointer.
//!
//! Each Editor window has its own session; nothing outside it holds its state, so any
//! number of Editors work side by side. Inputs are copied in when it is created (from the
//! `Windows` registry); finished exports go out to Quick access and History.
//!
//! `paint` may run on Qt's render thread: everything it draws is prepared on the GUI thread
//! into [`Scene`] first.

use std::path::{Path, PathBuf};
use std::pin::Pin;
use std::sync::Arc;

use cxx_qt::CxxQtType;
use cxx_qt_lib::{QPainter, QPointF, QString, QUrl};
use recap_annotate::{
    Annotator, DisplayList, DrawOptions, Pt, RectF, Rgba, STROKE_SIZES, Style, Tool,
};
use recap_beautify::{Aspect, Beautify, Layout, PRESETS};
use recap_core::selection::CursorHint;
use recap_core::settings::ImageFormat;
use recap_core::{Capture, Frame, PxRect, fsutil, naming};

use crate::bridge::{native, windows};
use crate::context;
use crate::controller;
use crate::qt_painter::{QtPainter, qt_measure};

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!(<QtQuick/QQuickPaintedItem>);
        type QQuickPaintedItem;

        include!("cxx-qt-lib/qpainter.h");
        type QPainter = cxx_qt_lib::QPainter;
        include!("cxx-qt-lib/qsizef.h");
        type QSizeF = cxx_qt_lib::QSizeF;
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
        include!("cxx-qt-lib/qpointf.h");
        type QPointF = cxx_qt_lib::QPointF;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[base = QQuickPaintedItem]
        // --- the image
        /// File name in the top bar, e.g. `Screenshot 2026-12-04 14-32-07.png`.
        #[qproperty(QString, name, READ, NOTIFY)]
        /// `W × H` of the image.
        #[qproperty(QString, image_size, READ, NOTIFY)]
        #[qproperty(bool, has_image, READ, NOTIFY)]
        /// View zoom, percent (fit, never above 100).
        #[qproperty(i32, zoom, READ, NOTIFY)]
        /// Unsaved changes (closing asks first).
        #[qproperty(bool, dirty, READ, NOTIFY)]
        /// A `Qt::CursorShape` for the pointer over the canvas.
        #[qproperty(i32, cursor_shape, READ, NOTIFY)]
        // --- annotations (same names as `Overlay`, so the shared toolbar works with both)
        #[qproperty(QString, tool, READ, NOTIFY)]
        #[qproperty(QString, colour, READ, NOTIFY)]
        #[qproperty(i32, stroke_size, READ, NOTIFY)]
        #[qproperty(bool, can_undo, READ, NOTIFY)]
        #[qproperty(bool, can_redo, READ, NOTIFY)]
        #[qproperty(bool, shape_selected, READ, NOTIFY)]
        #[qproperty(bool, text_editing, READ, NOTIFY)]
        /// Where typed text starts, in item coordinates.
        #[qproperty(QPointF, text_pos, READ, NOTIFY)]
        #[qproperty(f64, text_font_px, READ, NOTIFY)]
        #[qproperty(QString, text_colour, READ, NOTIFY)]
        /// A crop is pending (the crop bar shows).
        #[qproperty(bool, cropping, READ, NOTIFY)]
        /// `W × H` of the pending crop.
        #[qproperty(QString, crop_label, READ, NOTIFY)]
        // --- Beautify
        #[qproperty(bool, beautify, READ, WRITE = set_beautify, NOTIFY)]
        /// Gradient colours, `#rrggbb`.
        #[qproperty(QString, colour1, READ, WRITE = set_colour1, NOTIFY)]
        #[qproperty(QString, colour2, READ, WRITE = set_colour2, NOTIFY)]
        /// The preset in use, or -1 for custom colours.
        #[qproperty(i32, preset, READ, NOTIFY)]
        #[qproperty(f64, angle, READ, WRITE = set_angle, NOTIFY)]
        #[qproperty(f64, padding, READ, WRITE = set_padding, NOTIFY)]
        #[qproperty(f64, corner_radius, READ, WRITE = set_corner_radius, NOTIFY)]
        #[qproperty(f64, shadow, READ, WRITE = set_shadow, NOTIFY)]
        /// `auto`, `16:9`, `4:3`, `1:1`, `9:16`.
        #[qproperty(QString, aspect, READ, WRITE = set_aspect, NOTIFY)]
        // --- export
        /// `png` or `jpg`.
        #[qproperty(QString, format, READ, WRITE = set_format, NOTIFY)]
        /// 1 or 2.
        #[qproperty(i32, export_scale, READ, WRITE = set_export_scale, NOTIFY)]
        /// `W × H` of the export.
        #[qproperty(QString, output_size, READ, NOTIFY)]
        type EditorSession = super::EditorSessionRust;

        fn set_beautify(self: Pin<&mut EditorSession>, v: bool);
        fn set_colour1(self: Pin<&mut EditorSession>, v: QString);
        fn set_colour2(self: Pin<&mut EditorSession>, v: QString);
        fn set_angle(self: Pin<&mut EditorSession>, v: f64);
        fn set_padding(self: Pin<&mut EditorSession>, v: f64);
        fn set_corner_radius(self: Pin<&mut EditorSession>, v: f64);
        fn set_shadow(self: Pin<&mut EditorSession>, v: f64);
        fn set_aspect(self: Pin<&mut EditorSession>, v: QString);
        fn set_format(self: Pin<&mut EditorSession>, v: QString);
        fn set_export_scale(self: Pin<&mut EditorSession>, v: i32);

        /// Take the input of `Windows` request `id` (once, when the window is created).
        #[qinvokable]
        fn load_request(self: Pin<&mut EditorSession>, id: i32) -> bool;
        /// Open an image file (`file://` URL or path). Clears the annotations.
        #[qinvokable]
        fn open_file(self: Pin<&mut EditorSession>, url: QString) -> bool;
        /// `Ctrl+V`: the image on the clipboard.
        #[qinvokable]
        fn paste(self: Pin<&mut EditorSession>) -> bool;
        /// The item was resized: fit the view again.
        #[qinvokable]
        fn relayout(self: Pin<&mut EditorSession>);

        #[qinvokable]
        fn pointer_pressed(self: Pin<&mut EditorSession>, x: f64, y: f64);
        #[qinvokable]
        fn pointer_moved(self: Pin<&mut EditorSession>, x: f64, y: f64, shift: bool, pressed: bool);
        #[qinvokable]
        fn pointer_released(self: Pin<&mut EditorSession>, x: f64, y: f64);

        #[qinvokable]
        fn set_tool(self: Pin<&mut EditorSession>, tool: QString);
        #[qinvokable]
        fn tool_key(self: Pin<&mut EditorSession>, key: QString) -> bool;
        #[qinvokable]
        fn set_colour(self: Pin<&mut EditorSession>, colour: QString);
        #[qinvokable]
        fn set_stroke_size(self: Pin<&mut EditorSession>, size: i32);
        #[qinvokable]
        fn undo(self: Pin<&mut EditorSession>);
        #[qinvokable]
        fn redo(self: Pin<&mut EditorSession>);
        #[qinvokable]
        fn delete_selected(self: Pin<&mut EditorSession>) -> bool;
        #[qinvokable]
        fn set_draft_text(self: Pin<&mut EditorSession>, text: QString);
        #[qinvokable]
        fn commit_text(self: Pin<&mut EditorSession>);
        #[qinvokable]
        fn cancel_text(self: Pin<&mut EditorSession>);
        /// `Enter` with a pending crop.
        #[qinvokable]
        fn apply_crop(self: Pin<&mut EditorSession>) -> bool;
        #[qinvokable]
        fn cancel_crop(self: Pin<&mut EditorSession>);
        /// `Esc`: cancel the crop, deselect.
        #[qinvokable]
        fn escape(self: Pin<&mut EditorSession>);

        /// Pick one of the 12 gradient presets.
        #[qinvokable]
        fn apply_preset(self: Pin<&mut EditorSession>, index: i32);
        /// `#rrggbb` pair of preset `index`, for the swatches.
        #[qinvokable]
        fn preset_colours(self: &EditorSession, index: i32) -> QString;

        /// Done: the Enter action from Settings › Capture (copy, save or both), then the
        /// result goes to Quick access. True when the window may close.
        #[qinvokable]
        fn done(self: Pin<&mut EditorSession>) -> bool;
        /// Save to `~/Pictures/Recap/<name>-edited.<ext>` (Ctrl+S). True on success.
        #[qinvokable]
        fn save(self: Pin<&mut EditorSession>) -> bool;
        /// Copy the composed PNG.
        #[qinvokable]
        fn copy(self: Pin<&mut EditorSession>);
        /// Settings (gear): not built yet.
        #[qinvokable]
        fn open_settings(self: Pin<&mut EditorSession>);

        /// Show a toast with `icon`; `tone` is `ok`, `info` or `error`.
        #[qsignal]
        fn toast(self: Pin<&mut EditorSession>, text: QString, icon: QString, tone: QString);

        #[cxx_override]
        unsafe fn paint(self: Pin<&mut EditorSession>, painter: *mut QPainter);
    }

    unsafe extern "RustQt" {
        #[inherit]
        fn update(self: Pin<&mut EditorSession>);
        #[inherit]
        fn size(self: &EditorSession) -> QSizeF;
    }

    impl cxx_qt::Constructor<(), NewArguments = (), BaseArguments = (), InitializeArguments = ()>
        for EditorSession
    {
    }
}

/// Where the frame sits in the item, in item pixels.
#[derive(Debug, Clone, Copy)]
struct View {
    /// Item pixels per output pixel.
    s: f64,
    ox: f64,
    oy: f64,
    layout: Layout,
}

impl View {
    /// Item point → image pixel.
    fn to_image(self, x: f64, y: f64) -> Pt {
        let l = &self.layout;
        Pt::new(
            (x - self.ox) / self.s - l.image.x,
            (y - self.oy) / self.s - l.image.y,
        )
    }

    /// Image pixel → item point.
    fn to_item(self, p: Pt) -> (f64, f64) {
        let l = &self.layout;
        (
            self.ox + (l.image.x + p.x) * self.s,
            self.oy + (l.image.y + p.y) * self.s,
        )
    }
}

/// What `paint` draws, prepared on the GUI thread.
#[derive(Default)]
struct Scene {
    view: Option<View>,
    base: Option<Frame>,
    colours: [Rgba; 2],
    /// Preview shadow at the view's zoom, and what it was made for.
    shadow: Option<(Frame, (f64, f64))>,
    shadow_key: Option<(Layout, u64)>,
    ops: DisplayList,
}

pub struct EditorSessionRust {
    name: QString,
    image_size: QString,
    has_image: bool,
    zoom: i32,
    dirty: bool,
    cursor_shape: i32,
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
    cropping: bool,
    crop_label: QString,
    beautify: bool,
    colour1: QString,
    colour2: QString,
    preset: i32,
    angle: f64,
    padding: f64,
    corner_radius: f64,
    shadow: f64,
    aspect: QString,
    format: QString,
    export_scale: i32,
    output_size: QString,

    ann: Option<Annotator>,
    b: Beautify,
    /// The style a new image starts with (Settings › Annotation, then whatever is in use).
    style: Style,
    pointer: Option<Pt>,
    scene: Scene,
}

impl Default for EditorSessionRust {
    fn default() -> Self {
        let b = Beautify::default();
        Self {
            name: QString::default(),
            image_size: QString::default(),
            has_image: false,
            zoom: 100,
            dirty: false,
            cursor_shape: 0,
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
            cropping: false,
            crop_label: QString::default(),
            beautify: b.enabled,
            colour1: QString::from(&b.colours[0]),
            colour2: QString::from(&b.colours[1]),
            preset: 0,
            angle: b.angle,
            padding: b.padding,
            corner_radius: b.radius,
            shadow: b.shadow,
            aspect: QString::from(b.aspect.id()),
            format: QString::from("png"),
            export_scale: 1,
            output_size: QString::default(),
            ann: None,
            b,
            style: Style::default(),
            pointer: None,
            scene: Scene::default(),
        }
    }
}

impl cxx_qt::Constructor<()> for qobject::EditorSession {
    type NewArguments = ();
    type BaseArguments = ();
    type InitializeArguments = ();

    fn route_arguments(_: ()) -> ((), (), ()) {
        ((), (), ())
    }

    fn new(_: ()) -> EditorSessionRust {
        // Defaults are copied once, at creation: an open editor never changes tool or
        // colour under the user (architecture §04 › Settings store).
        let settings = context::get().settings.get();
        let a = &settings.annotation;
        let mut s = EditorSessionRust {
            style: Style {
                tool: Tool::from(a.tool),
                colour: Rgba::parse_hex(&a.colour).unwrap_or(Style::default().colour),
                size: a.stroke.width() as f64,
            },
            ..EditorSessionRust::default()
        };
        if settings.files.editor_format == ImageFormat::Jpg {
            s.format = QString::from("jpg");
        }
        s
    }
}

fn qs(s: &str) -> QString {
    QString::from(s)
}

/// `Qt::CursorShape` values.
fn qt_cursor(c: CursorHint) -> i32 {
    match c {
        CursorHint::Arrow => 0,
        CursorHint::Crosshair => 2,
        CursorHint::Text => 4,
        CursorHint::Move => 9,
        CursorHint::Grab => 17,
        CursorHint::Grabbing => 18,
        CursorHint::ResizeVertical => 5,
        CursorHint::ResizeHorizontal => 6,
        CursorHint::ResizeDiagonalUp => 7,
        CursorHint::ResizeDiagonalDown => 8,
    }
}

fn stem_of(name: &str) -> String {
    Path::new(name)
        .file_stem()
        .map(|s| s.to_string_lossy().into_owned())
        .unwrap_or_else(|| "Image".into())
}

impl qobject::EditorSession {
    // ----- loading ----------------------------------------------------------------------

    fn load_request(mut self: Pin<&mut Self>, id: i32) -> bool {
        match windows::take(id) {
            Some(windows::OpenRequest::Editor(input)) => {
                let frame = Arc::unwrap_or_clone(input.frame);
                self.as_mut().set_image(frame, &input.name);
                true
            }
            _ => false,
        }
    }

    fn open_file(mut self: Pin<&mut Self>, url: QString) -> bool {
        let s = url.to_string();
        let path = if s.starts_with("file:") {
            PathBuf::from(QUrl::from(&url).to_local_file_or_default().to_string())
        } else {
            PathBuf::from(s)
        };
        match native::load_image(&path) {
            Some(frame) => {
                let name = path
                    .file_name()
                    .map(|n| n.to_string_lossy().into_owned())
                    .unwrap_or_else(|| "Image.png".into());
                self.as_mut().set_image(frame, &name);
                true
            }
            None => {
                let msg = format!(
                    "Could not open {}",
                    path.file_name()
                        .map(|n| n.to_string_lossy())
                        .unwrap_or_default()
                );
                self.as_mut().toast(qs(&msg), qs("warn"), qs("error"));
                false
            }
        }
    }

    fn paste(mut self: Pin<&mut Self>) -> bool {
        match native::clipboard_image() {
            Some(frame) => {
                self.as_mut().set_image(frame, "Pasted image.png");
                true
            }
            None => false,
        }
    }

    /// A new image: annotations cleared, sizes scaled to it (FEATURES › 03 › Loading).
    fn set_image(mut self: Pin<&mut Self>, frame: Frame, name: &str) {
        let unit = recap_beautify::unit(frame.size());
        let style = self.ann.as_ref().map_or(self.style, |a| a.style());
        let ann = Annotator::new(style, unit, Some(frame), &Tool::ALL).with_measure(qt_measure());
        {
            let mut r = self.as_mut().rust_mut();
            r.ann = Some(ann);
            r.scene.shadow_key = None;
        }
        self.as_mut().set_prop_name(name);
        self.as_mut().set_dirty(false);
        self.refresh();
    }

    fn relayout(self: Pin<&mut Self>) {
        self.refresh();
    }

    // ----- pointer ----------------------------------------------------------------------

    fn image_point(&self, x: f64, y: f64) -> Option<Pt> {
        Some(self.scene.view?.to_image(x, y))
    }

    fn inside_image(&self, p: Pt) -> bool {
        self.ann.as_ref().and_then(|a| a.base()).is_some_and(|b| {
            p.x >= 0.0 && p.y >= 0.0 && p.x <= b.width() as f64 && p.y <= b.height() as f64
        })
    }

    fn pointer_pressed(mut self: Pin<&mut Self>, x: f64, y: f64) {
        let Some(p) = self.image_point(x, y) else {
            return;
        };
        let typing = self.ann.as_ref().is_some_and(|a| a.text_draft().is_some());
        // A handle on the image's edge reaches a little outside it.
        let on_handle = self.ann.as_ref().is_some_and(|a| a.handle_at(p).is_some());
        // Outside the image only finishes typing (and starts nothing).
        if !typing && !on_handle && !self.inside_image(p) {
            return;
        }
        self.as_mut().edit(|a| {
            a.press(p);
        });
    }

    fn pointer_moved(mut self: Pin<&mut Self>, x: f64, y: f64, shift: bool, pressed: bool) {
        let Some(p) = self.image_point(x, y) else {
            return;
        };
        self.as_mut().rust_mut().pointer = Some(p);
        let dragging = pressed && self.ann.as_ref().is_some_and(|a| a.is_dragging());
        if dragging {
            self.as_mut().edit(|a| a.motion(p, shift));
        } else {
            self.as_mut().sync_cursor();
        }
    }

    fn pointer_released(mut self: Pin<&mut Self>, x: f64, y: f64) {
        let at = self.image_point(x, y);
        if let Some(p) = at {
            self.as_mut().rust_mut().pointer = Some(p);
        }
        if self.ann.as_ref().is_some_and(|a| a.is_dragging()) {
            self.edit(|a| match at {
                Some(p) => a.release_at(p),
                None => a.release(),
            });
        }
    }

    fn sync_cursor(mut self: Pin<&mut Self>) {
        let hint = match (&self.ann, self.pointer) {
            (Some(a), Some(p)) if self.inside_image(p) || a.handle_at(p).is_some() => {
                if a.is_dragging() {
                    a.select_cursor(p).unwrap_or(CursorHint::Crosshair)
                } else {
                    match a.tool() {
                        Tool::Select => a.select_cursor(p).unwrap_or(CursorHint::Arrow),
                        Tool::Text => CursorHint::Text,
                        _ => CursorHint::Crosshair,
                    }
                }
            }
            _ => CursorHint::Arrow,
        };
        let c = qt_cursor(hint);
        if self.cursor_shape != c {
            self.as_mut().rust_mut().cursor_shape = c;
            self.as_mut().cursor_shape_changed();
        }
    }

    // ----- annotations ------------------------------------------------------------------

    /// Change the annotations through `f`; marks the image changed if shapes or the base
    /// did, then redraws.
    fn edit<R>(mut self: Pin<&mut Self>, f: impl FnOnce(&mut Annotator) -> R) -> Option<R> {
        let (r, changed) = {
            let mut rust = self.as_mut().rust_mut();
            let a = rust.ann.as_mut()?;
            let before = (a.shapes().to_vec(), a.base().map(Frame::size));
            let r = f(a);
            let changed =
                a.shapes() != before.0.as_slice() || a.base().map(Frame::size) != before.1;
            (r, changed)
        };
        if changed {
            self.as_mut().set_dirty(true);
        }
        self.refresh();
        Some(r)
    }

    fn set_tool(self: Pin<&mut Self>, tool: QString) {
        if let Some(t) = Tool::from_id(&tool.to_string()) {
            self.edit(|a| a.set_tool(t));
        }
    }

    fn tool_key(self: Pin<&mut Self>, key: QString) -> bool {
        let key = key.to_string();
        let mut chars = key.chars();
        let (Some(k), None) = (chars.next(), chars.next()) else {
            return false;
        };
        self.edit(|a| a.key(k)).unwrap_or(false)
    }

    fn set_colour(self: Pin<&mut Self>, colour: QString) {
        if let Some(c) = Rgba::parse_hex(&colour.to_string()) {
            self.edit(|a| a.set_colour(c));
        }
    }

    fn set_stroke_size(self: Pin<&mut Self>, size: i32) {
        let size = size as f64;
        if STROKE_SIZES.contains(&size) {
            self.edit(|a| a.set_size(size));
        }
    }

    fn undo(self: Pin<&mut Self>) {
        self.edit(|a| a.undo());
    }

    fn redo(self: Pin<&mut Self>) {
        self.edit(|a| a.redo());
    }

    fn delete_selected(self: Pin<&mut Self>) -> bool {
        self.edit(|a| a.delete_selected()).unwrap_or(false)
    }

    fn set_draft_text(mut self: Pin<&mut Self>, text: QString) {
        // The editor box draws the text while typing; nothing to redraw.
        let text = text.to_string();
        if let Some(a) = self.as_mut().rust_mut().ann.as_mut() {
            a.set_text(&text);
        }
    }

    fn commit_text(self: Pin<&mut Self>) {
        self.edit(|a| a.commit_text());
    }

    fn cancel_text(self: Pin<&mut Self>) {
        self.edit(|a| a.cancel_text());
    }

    fn apply_crop(mut self: Pin<&mut Self>) -> bool {
        match self.as_mut().edit(|a| a.apply_crop()).flatten() {
            Some(size) => {
                let msg = format!("Cropped to {}", size.label());
                self.as_mut().toast(qs(&msg), qs("crop"), qs("ok"));
                true
            }
            None => false,
        }
    }

    fn cancel_crop(self: Pin<&mut Self>) {
        self.edit(|a| a.cancel_crop());
    }

    fn escape(self: Pin<&mut Self>) {
        self.edit(|a| {
            if !a.cancel_text() {
                a.cancel_crop();
                a.deselect();
            }
        });
    }

    // ----- Beautify ---------------------------------------------------------------------

    fn change_beautify(mut self: Pin<&mut Self>, f: impl FnOnce(&mut Beautify)) {
        let before = self.b.clone();
        f(&mut self.as_mut().rust_mut().b);
        if self.b != before {
            self.as_mut().set_dirty(true);
            self.refresh();
        }
    }

    fn set_beautify(self: Pin<&mut Self>, v: bool) {
        self.change_beautify(|b| b.enabled = v);
    }

    fn set_colour1(self: Pin<&mut Self>, v: QString) {
        let v = v.to_string();
        if Rgba::parse_hex(&v).is_some() {
            self.change_beautify(|b| b.colours[0] = v.to_lowercase());
        }
    }

    fn set_colour2(self: Pin<&mut Self>, v: QString) {
        let v = v.to_string();
        if Rgba::parse_hex(&v).is_some() {
            self.change_beautify(|b| b.colours[1] = v.to_lowercase());
        }
    }

    fn set_angle(self: Pin<&mut Self>, v: f64) {
        self.change_beautify(|b| b.angle = v.clamp(0.0, 360.0).round());
    }

    fn set_padding(self: Pin<&mut Self>, v: f64) {
        self.change_beautify(|b| b.padding = v.clamp(0.0, recap_beautify::PADDING_MAX).round());
    }

    fn set_corner_radius(self: Pin<&mut Self>, v: f64) {
        self.change_beautify(|b| b.radius = v.clamp(0.0, recap_beautify::RADIUS_MAX).round());
    }

    fn set_shadow(self: Pin<&mut Self>, v: f64) {
        self.change_beautify(|b| b.shadow = v.clamp(0.0, recap_beautify::SHADOW_MAX).round());
    }

    fn set_aspect(self: Pin<&mut Self>, v: QString) {
        if let Some(a) = Aspect::from_id(&v.to_string()) {
            self.change_beautify(|b| b.aspect = a);
        }
    }

    fn apply_preset(self: Pin<&mut Self>, index: i32) {
        if let Some(p) = usize::try_from(index).ok().and_then(|i| PRESETS.get(i)) {
            self.change_beautify(|b| b.colours = p.map(String::from));
        }
    }

    fn preset_colours(&self, index: i32) -> QString {
        usize::try_from(index)
            .ok()
            .and_then(|i| PRESETS.get(i))
            .map_or_else(QString::default, |p| qs(&format!("{} {}", p[0], p[1])))
    }

    fn set_format(mut self: Pin<&mut Self>, v: QString) {
        let v = v.to_string();
        if (v == "png" || v == "jpg") && self.format.to_string() != v {
            self.as_mut().rust_mut().format = qs(&v);
            self.as_mut().format_changed();
        }
    }

    fn set_export_scale(mut self: Pin<&mut Self>, v: i32) {
        if (v == 1 || v == 2) && self.export_scale != v {
            self.as_mut().rust_mut().export_scale = v;
            self.as_mut().export_scale_changed();
            self.refresh();
        }
    }

    // ----- export -----------------------------------------------------------------------

    /// The image with its annotations (no selection outline, no crop overlay).
    fn flatten(mut self: Pin<&mut Self>) -> Option<Frame> {
        let committed = self
            .as_mut()
            .rust_mut()
            .ann
            .as_mut()
            .is_some_and(|a| a.commit_text());
        if committed {
            self.as_mut().set_dirty(true);
            self.as_mut().refresh();
        }
        let a = self.ann.as_ref()?;
        let base = a.base()?.clone();
        let mut ops = DisplayList::new();
        a.draw(
            &mut ops,
            &DrawOptions {
                clip: None,
                clean: true,
            },
        );
        if ops.ops.len() <= 2 {
            // Only save/restore: no shapes.
            return Some(base);
        }
        let region = PxRect::new(0, 0, base.width(), base.height());
        crate::qt_painter::render_over(&base, region, &ops)
    }

    /// The export: Beautify frame at the export scale.
    fn composed(mut self: Pin<&mut Self>) -> Option<Frame> {
        let flat = self.as_mut().flatten()?;
        crate::qt_painter::compose(&flat, &self.b, self.export_scale as f64)
    }

    fn done(mut self: Pin<&mut Self>) -> bool {
        let Some(out) = self.as_mut().composed() else {
            return false;
        };
        let (copy, save) = context::get()
            .settings
            .get()
            .capture
            .enter_action
            .copy_save();
        // Save first: if it fails the window stays open and shows the error.
        let saved = if save {
            match self.as_mut().write_file(&out) {
                Some(s) => Some(s),
                None => return false,
            }
        } else {
            None
        };
        // The clipboard needs the focused window: set it before the window closes.
        if copy && !self.as_mut().copy_frame(&out) {
            return false;
        }
        let size = out.size().label();
        let dest = match &saved {
            Some((p, _)) => p.clone(),
            None => self.planned_path().0,
        };
        let message = match (copy, saved.is_some()) {
            (true, true) => format!("Copied {size} · saved to {}", naming::contract_tilde(&dest)),
            (true, false) => format!("Copied {size} to clipboard"),
            _ => format!("Saved to {}", naming::contract_tilde(&dest)),
        };
        println!("{message}");
        self.as_mut().set_dirty(false);
        let icon = if copy { "check" } else { "save" };
        finished(out, dest, saved.map(|(_, b)| b), Some((message, icon)));
        true
    }

    fn save(mut self: Pin<&mut Self>) -> bool {
        let Some(out) = self.as_mut().composed() else {
            return false;
        };
        let Some((dest, bytes)) = self.as_mut().write_file(&out) else {
            return false;
        };
        let msg = format!(
            "Saved {} → {}",
            out.size().label(),
            naming::contract_tilde(&dest)
        );
        println!("{msg}");
        self.as_mut().toast(qs(&msg), qs("save"), qs("ok"));
        self.as_mut().set_dirty(false);
        finished(out, dest, Some(bytes), None);
        true
    }

    fn copy(mut self: Pin<&mut Self>) {
        let Some(out) = self.as_mut().composed() else {
            return;
        };
        if self.as_mut().copy_frame(&out) {
            let msg = format!("Copied {} to clipboard", out.size().label());
            self.as_mut().toast(qs(&msg), qs("copy"), qs("ok"));
        }
    }

    /// `~/Pictures/Recap/<name>-edited.<ext>` (not taken yet) and the extension.
    fn planned_path(&self) -> (PathBuf, &'static str) {
        let ext = if self.format.to_string() == "jpg" {
            "jpg"
        } else {
            "png"
        };
        let stem = format!("{}-edited", stem_of(&self.name.to_string()));
        let dir = context::get().settings.get().files.screenshots_path();
        (naming::unique_path(&dir, &stem, ext), ext)
    }

    /// Encode `out` in the chosen format and write it to [`Self::planned_path`]. Errors
    /// are shown as a toast.
    fn write_file(mut self: Pin<&mut Self>, out: &Frame) -> Option<(PathBuf, u64)> {
        let (dest, ext) = self.planned_path();
        let (fmt, quality) = if ext == "jpg" {
            (
                "JPG",
                context::get().settings.get().files.jpg_quality as i32,
            )
        } else {
            ("PNG", -1)
        };
        let Some(bytes) = native::encode(out, fmt, quality) else {
            self.as_mut()
                .toast(qs("Could not encode the image"), qs("warn"), qs("error"));
            return None;
        };
        if let Err(e) = fsutil::write_atomic(&dest, &bytes) {
            eprintln!("recap: could not save {}: {e}", dest.display());
            self.as_mut()
                .toast(qs(&format!("Could not save: {e}")), qs("warn"), qs("error"));
            return None;
        }
        Some((dest, bytes.len() as u64))
    }

    /// Put `out` on the clipboard. False, with an error toast, when that fails.
    fn copy_frame(mut self: Pin<&mut Self>, out: &Frame) -> bool {
        if native::set_clipboard_image(out) {
            native::hold_clipboard();
            true
        } else {
            self.as_mut().toast(
                qs("Could not copy to the clipboard"),
                qs("warn"),
                qs("error"),
            );
            false
        }
    }

    /// The gear button and Ctrl+, open Settings at the section for this window.
    fn open_settings(self: Pin<&mut Self>) {
        crate::bridge::windows::open_settings("annotation");
    }

    // ----- state → properties and scene ------------------------------------------------

    fn set_dirty(mut self: Pin<&mut Self>, v: bool) {
        if self.dirty != v {
            self.as_mut().rust_mut().dirty = v;
            self.as_mut().dirty_changed();
        }
    }

    fn set_prop_name(mut self: Pin<&mut Self>, name: &str) {
        let v = qs(name);
        if self.name != v {
            self.as_mut().rust_mut().name = v;
            self.as_mut().name_changed();
        }
    }

    /// Re-fit the view, rebuild what `paint` draws, update every property, redraw.
    fn refresh(mut self: Pin<&mut Self>) {
        let size = self.size();
        let (w, h) = (size.width(), size.height());

        // View and scene.
        let built = self.ann.as_ref().and_then(|a| {
            let base = a.base()?.clone();
            let l = recap_beautify::layout(base.size(), &self.b);
            let (cw, ch) = (l.canvas.width as f64, l.canvas.height as f64);
            let s = (1.0f64).min((w - 80.0) / cw).min((h - 90.0) / ch).max(0.01);
            let view = View {
                s,
                ox: (w - cw * s) / 2.0,
                oy: (h - ch * s) / 2.0,
                layout: l,
            };
            let mut ops = DisplayList::new();
            a.draw(
                &mut ops,
                &DrawOptions {
                    clip: None,
                    clean: false,
                },
            );
            Some((view, base, ops))
        });
        {
            let b = self.b.clone();
            let mut r = self.as_mut().rust_mut();
            match built {
                Some((view, base, ops)) => {
                    let key = (view.layout, view.s.to_bits());
                    if r.scene.shadow_key != Some(key) {
                        r.scene.shadow = recap_beautify::shadow_image(&view.layout, view.s);
                        r.scene.shadow_key = Some(key);
                    }
                    r.scene.colours = [
                        Rgba::parse_hex(&b.colours[0]).unwrap_or(Rgba::BLACK),
                        Rgba::parse_hex(&b.colours[1]).unwrap_or(Rgba::BLACK),
                    ];
                    r.scene.view = Some(view);
                    r.scene.base = Some(base);
                    r.scene.ops = ops;
                }
                None => {
                    r.scene = Scene::default();
                }
            }
        }

        // Properties.
        macro_rules! set {
            ($field:ident, $value:expr, $notify:ident) => {{
                let value = $value;
                if self.$field != value {
                    self.as_mut().rust_mut().$field = value;
                    self.as_mut().$notify();
                }
            }};
        }
        let view = self.scene.view;
        let base_size = self.scene.base.as_ref().map(Frame::size);
        set!(has_image, base_size.is_some(), has_image_changed);
        set!(
            image_size,
            qs(&base_size.map(|s| s.label()).unwrap_or_default()),
            image_size_changed
        );
        set!(
            zoom,
            view.map_or(100, |v| (v.s * 100.0).round() as i32),
            zoom_changed
        );
        let scale = self.export_scale as u32;
        set!(
            output_size,
            qs(&view.map_or(String::new(), |v| {
                format!(
                    "{} × {}",
                    v.layout.canvas.width * scale,
                    v.layout.canvas.height * scale
                )
            })),
            output_size_changed
        );

        let b = self.b.clone();
        set!(beautify, b.enabled, beautify_changed);
        set!(colour1, qs(&b.colours[0]), colour1_changed);
        set!(colour2, qs(&b.colours[1]), colour2_changed);
        set!(preset, b.preset().map_or(-1, |p| p as i32), preset_changed);
        set!(angle, b.angle, angle_changed);
        set!(padding, b.padding, padding_changed);
        set!(corner_radius, b.radius, corner_radius_changed);
        set!(shadow, b.shadow, shadow_changed);
        set!(aspect, qs(b.aspect.id()), aspect_changed);

        struct A {
            style: Style,
            can_undo: bool,
            can_redo: bool,
            selected: bool,
            text: Option<(QPointF, f64, String)>,
            crop: Option<String>,
        }
        let a = self.ann.as_ref().map(|a| A {
            style: a.style(),
            can_undo: a.can_undo(),
            can_redo: a.can_redo(),
            selected: a.selected().is_some(),
            text: a.text_draft().and_then(|t| {
                let v = view?;
                let (x, y) = v.to_item(t.at);
                Some((QPointF::new(x, y), t.font_px() * v.s, t.colour.to_hex()))
            }),
            crop: a
                .pending_crop()
                .map(|c| format!("{} × {}", c.w.round() as i64, c.h.round() as i64)),
        });
        if let Some(a) = a {
            self.as_mut().rust_mut().style = a.style;
            set!(tool, qs(a.style.tool.id()), tool_changed);
            set!(colour, qs(&a.style.colour.to_hex()), colour_changed);
            set!(stroke_size, a.style.size as i32, stroke_size_changed);
            set!(can_undo, a.can_undo, can_undo_changed);
            set!(can_redo, a.can_redo, can_redo_changed);
            set!(shape_selected, a.selected, shape_selected_changed);
            if let Some((pos, px, colour)) = &a.text {
                set!(text_pos, pos.clone(), text_pos_changed);
                set!(text_font_px, *px, text_font_px_changed);
                set!(text_colour, qs(colour), text_colour_changed);
            }
            set!(text_editing, a.text.is_some(), text_editing_changed);
            set!(cropping, a.crop.is_some(), cropping_changed);
            set!(
                crop_label,
                qs(&a.crop.unwrap_or_default()),
                crop_label_changed
            );
        }
        self.as_mut().sync_cursor();
        self.update();
    }

    unsafe fn paint(self: Pin<&mut Self>, painter: *mut QPainter) {
        let sc = &self.scene;
        let (Some(view), Some(base)) = (sc.view, sc.base.as_ref()) else {
            return;
        };
        // SAFETY: Qt passes a valid painter for the duration of the call.
        let Some(painter) = (unsafe { painter.as_mut() }) else {
            return;
        };
        let mut p = QtPainter::new(unsafe { Pin::new_unchecked(painter) });
        let l = &view.layout;
        let s = view.s;
        p.translate(view.ox, view.oy);
        if let Some((a, b)) = l.gradient {
            let canvas = RectF::new(
                0.0,
                0.0,
                l.canvas.width as f64 * s,
                l.canvas.height as f64 * s,
            );
            p.gradient(canvas, (a.0 * s, a.1 * s), (b.0 * s, b.1 * s), sc.colours);
        }
        if let Some((frame, (x, y))) = &sc.shadow {
            p.image_smooth(
                RectF::new(*x, *y, frame.width() as f64, frame.height() as f64),
                frame,
            );
        }
        let target = RectF::new(l.image.x * s, l.image.y * s, l.image.w * s, l.image.h * s);
        use recap_annotate::Painter;
        p.save();
        if l.radius > 0.0 {
            p.clip_path(&recap_annotate::Path::rounded_rect(target, l.radius * s));
        }
        p.image_smooth(target, base);
        p.translate(target.x, target.y);
        p.scale(s);
        sc.ops.replay(&mut p);
        p.restore();
    }
}

/// An export finished: it goes to Quick access and History like any capture
/// (architecture §05 › SessionEvent::CaptureFinished). `path` is where it was saved, or,
/// when it was only copied (`bytes` is `None`), the name it would be saved under.
/// `toast` goes above the cards, for when the window closes (Done).
fn finished(
    frame: Frame,
    path: PathBuf,
    bytes: Option<u64>,
    toast: Option<(String, &'static str)>,
) {
    let settings = context::get().settings.get();
    let name = path
        .file_name()
        .map(|n| n.to_string_lossy().into_owned())
        .unwrap_or_default();
    let frame = Arc::new(frame);
    let card = settings.quick_access.show_after_capture.then(|| {
        controller::with(|c| {
            let screen = c.quick_screen();
            let (id, pushed_out) = c.add_capture(
                Capture::Image {
                    path: bytes.map(|_| path.clone()),
                    frame: frame.clone(),
                },
                name.clone(),
                path.clone(),
                screen,
            );
            crate::bridge::quick_access::discard_files(&pushed_out);
            if let Some(bytes) = bytes {
                c.quick_mut(|q| q.mark_saved(id, path.clone(), bytes));
            }
            if let Some((text, icon)) = toast {
                c.push_quick_toast(text, icon);
            }
            native::set_cards_shown(true);
            id
        })
    });
    // Captures that were only copied are kept only if Settings says so.
    if bytes.is_some() || settings.history.keep_copied {
        let saved = bytes.map(|b| (path, b));
        crate::history_jobs::add_screenshot(frame, saved, name, move |entry| {
            if let Some(card) = card {
                // Linking happens on the GUI thread, where the controller lives.
                windows::on_gui_thread(move || {
                    controller::with(|c| c.quick_mut(|q| q.set_history_id(card, entry)));
                });
            }
        });
    }
    windows::capture_finished();
}
