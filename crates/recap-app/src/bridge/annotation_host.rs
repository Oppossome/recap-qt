//! The annotation controls QML calls, shared by every object that annotates an image: the
//! capture tool's `Overlay` and the `EditorSession`. Each one says where its [`Annotator`]
//! lives and how it shows a change ([`AnnotationHost`]); what the controls do is written
//! once, here. Not a cxx-qt bridge: the objects' invokables forward to these functions.

use std::pin::Pin;

use cxx_qt_lib::QString;
use recap_annotate::{Annotator, Rgba, STROKE_SIZES, Style, Tool};
use recap_core::settings::{AnnotationDefaults, Stroke};

use crate::context;

/// An object that owns an image's annotations.
pub trait AnnotationHost {
    /// Change the annotations through `f`, then show the result. `None`, and nothing shown,
    /// when there is nothing to annotate yet.
    fn edit<R>(self: Pin<&mut Self>, f: impl FnOnce(&mut Annotator) -> R) -> Option<R>;

    /// Change the annotations through `f` without showing anything: for the text being
    /// typed, which the QML text box draws itself.
    fn edit_quietly(self: Pin<&mut Self>, f: impl FnOnce(&mut Annotator));
}

pub fn set_tool<H: AnnotationHost>(host: Pin<&mut H>, tool: &QString) {
    if let Some(t) = Tool::from_id(&tool.to_string()) {
        host.edit(|a| a.set_tool(t));
    }
}

/// A key typed with no modifier: true if it picked a tool.
pub fn tool_key<H: AnnotationHost>(host: Pin<&mut H>, key: &QString) -> bool {
    let key = key.to_string();
    let mut chars = key.chars();
    let (Some(k), None) = (chars.next(), chars.next()) else {
        return false;
    };
    host.edit(|a| a.key(k)).unwrap_or(false)
}

pub fn set_colour<H: AnnotationHost>(host: Pin<&mut H>, colour: &QString) {
    if let Some(c) = Rgba::parse_hex(&colour.to_string()) {
        host.edit(|a| a.set_colour(c));
    }
}

pub fn set_stroke_size<H: AnnotationHost>(host: Pin<&mut H>, size: i32) {
    let size = size as f64;
    if STROKE_SIZES.contains(&size) {
        host.edit(|a| a.set_size(size));
    }
}

pub fn undo<H: AnnotationHost>(host: Pin<&mut H>) {
    host.edit(|a| a.undo());
}

pub fn redo<H: AnnotationHost>(host: Pin<&mut H>) {
    host.edit(|a| a.redo());
}

/// True if a shape was removed.
pub fn delete_selected<H: AnnotationHost>(host: Pin<&mut H>) -> bool {
    host.edit(|a| a.delete_selected()).unwrap_or(false)
}

pub fn set_draft_text<H: AnnotationHost>(host: Pin<&mut H>, text: &QString) {
    let text = text.to_string();
    host.edit_quietly(|a| {
        if a.text_draft().is_some_and(|t| t.text != text) {
            a.set_text(&text);
        }
    });
}

pub fn commit_text<H: AnnotationHost>(host: Pin<&mut H>) {
    host.edit(|a| a.commit_text());
}

pub fn cancel_text<H: AnnotationHost>(host: Pin<&mut H>) {
    host.edit(|a| a.cancel_text());
}

/// The starting style from Settings › Annotation.
pub fn style_from_settings(d: &AnnotationDefaults) -> Style {
    Style {
        tool: Tool::from(d.tool),
        colour: Rgba::parse_hex(&d.colour).unwrap_or(Style::default().colour),
        size: d.stroke.width() as f64,
    }
}

/// The Settings › Annotation stroke for a stroke size.
fn stroke_for(size: f64) -> Stroke {
    match size as u32 {
        0..=2 => Stroke::Thin,
        3..=4 => Stroke::Medium,
        _ => Stroke::Thick,
    }
}

/// With "Remember last used" on, the style in use becomes the next starting style.
pub fn remember_style(style: Style) {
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
