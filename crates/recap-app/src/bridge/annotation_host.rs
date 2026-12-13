//! The annotation controls QML calls, shared by every object that annotates an image: the
//! capture tool's `Overlay` and the `EditorSession`. Each one says where its [`Annotator`]
//! lives and how it shows a change ([`AnnotationHost`]); what the controls do is written
//! once, here. Not a cxx-qt bridge: each object expands [`controls`] into its own invokables.

use std::pin::Pin;

use recap_annotate::{Annotator, Rgba, Style, Tool};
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

/// The annotation invokables (`set_tool`, `undo`…), written once for every host: expand it
/// inside the host's `impl`. Their bridges declare them with the same names.
macro_rules! controls {
    () => {
        fn set_tool(self: Pin<&mut Self>, tool: QString) {
            if let Some(t) = recap_annotate::Tool::from_id(&tool.to_string()) {
                AnnotationHost::edit(self, |a| a.set_tool(t));
            }
        }

        /// A key typed with no modifier: true if it picked a tool.
        fn tool_key(self: Pin<&mut Self>, key: QString) -> bool {
            let key = key.to_string();
            let mut chars = key.chars();
            let (Some(k), None) = (chars.next(), chars.next()) else {
                return false;
            };
            AnnotationHost::edit(self, |a| a.key(k)).unwrap_or(false)
        }

        fn set_colour(self: Pin<&mut Self>, colour: QString) {
            if let Some(c) = recap_annotate::Rgba::parse_hex(&colour.to_string()) {
                AnnotationHost::edit(self, |a| a.set_colour(c));
            }
        }

        fn set_stroke_size(self: Pin<&mut Self>, size: i32) {
            let size = size as f64;
            if recap_annotate::STROKE_SIZES.contains(&size) {
                AnnotationHost::edit(self, |a| a.set_size(size));
            }
        }

        fn undo(self: Pin<&mut Self>) {
            AnnotationHost::edit(self, |a| a.undo());
        }

        fn redo(self: Pin<&mut Self>) {
            AnnotationHost::edit(self, |a| a.redo());
        }

        /// True if a shape was removed.
        fn delete_selected(self: Pin<&mut Self>) -> bool {
            AnnotationHost::edit(self, |a| a.delete_selected()).unwrap_or(false)
        }

        fn set_draft_text(self: Pin<&mut Self>, text: QString) {
            let text = text.to_string();
            AnnotationHost::edit_quietly(self, |a| {
                if a.text_draft().is_some_and(|t| t.text != text) {
                    a.set_text(&text);
                }
            });
        }

        fn commit_text(self: Pin<&mut Self>) {
            AnnotationHost::edit(self, |a| a.commit_text());
        }

        fn cancel_text(self: Pin<&mut Self>) {
            AnnotationHost::edit(self, |a| a.cancel_text());
        }
    };
}
pub(crate) use controls;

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
