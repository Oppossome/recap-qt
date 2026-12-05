//! Annotation tools and their keys (FEATURES › Annotation engine › Tools).

use recap_core::settings::ToolKind;

use crate::shape::ShapeKind;

#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash)]
pub enum Tool {
    Select,
    /// Editor only.
    Crop,
    Pen,
    Line,
    Arrow,
    Rect,
    Ellipse,
    Highlighter,
    Text,
    Step,
    Pixelate,
}

impl Tool {
    /// Every tool, in toolbar order (the image editor's rail).
    pub const ALL: [Tool; 11] = [
        Tool::Select,
        Tool::Crop,
        Tool::Pen,
        Tool::Line,
        Tool::Arrow,
        Tool::Rect,
        Tool::Ellipse,
        Tool::Highlighter,
        Tool::Text,
        Tool::Step,
        Tool::Pixelate,
    ];

    /// The capture tool (02) has everything except Crop.
    pub const CAPTURE: [Tool; 10] = [
        Tool::Select,
        Tool::Pen,
        Tool::Line,
        Tool::Arrow,
        Tool::Rect,
        Tool::Ellipse,
        Tool::Highlighter,
        Tool::Text,
        Tool::Step,
        Tool::Pixelate,
    ];

    /// Stable id shared with QML and `annotate.js`.
    pub fn id(self) -> &'static str {
        match self {
            Tool::Select => "select",
            Tool::Crop => "crop",
            Tool::Pen => "pen",
            Tool::Line => "line",
            Tool::Arrow => "arrow",
            Tool::Rect => "rect",
            Tool::Ellipse => "ellipse",
            Tool::Highlighter => "highlighter",
            Tool::Text => "text",
            Tool::Step => "step",
            Tool::Pixelate => "pixelate",
        }
    }

    pub fn from_id(id: &str) -> Option<Tool> {
        Tool::ALL.into_iter().find(|t| t.id() == id)
    }

    pub fn label(self) -> &'static str {
        match self {
            Tool::Select => "Select / move",
            Tool::Crop => "Crop",
            Tool::Pen => "Pen",
            Tool::Line => "Line",
            Tool::Arrow => "Arrow",
            Tool::Rect => "Rectangle",
            Tool::Ellipse => "Ellipse",
            Tool::Highlighter => "Highlighter",
            Tool::Text => "Text",
            Tool::Step => "Step counter",
            Tool::Pixelate => "Pixelate",
        }
    }

    /// The key that picks the tool (lower case).
    pub fn key(self) -> char {
        match self {
            Tool::Select => 'v',
            Tool::Crop => 'c',
            Tool::Pen => 'p',
            Tool::Line => 'l',
            Tool::Arrow => 'a',
            Tool::Rect => 'r',
            Tool::Ellipse => 'e',
            Tool::Highlighter => 'h',
            Tool::Text => 't',
            Tool::Step => 'n',
            Tool::Pixelate => 'b',
        }
    }

    pub fn from_key(c: char) -> Option<Tool> {
        let c = c.to_ascii_lowercase();
        Tool::ALL.into_iter().find(|t| t.key() == c)
    }

    /// The shape a drag with this tool makes. Select and Crop make none.
    pub fn shape_kind(self) -> Option<ShapeKind> {
        Some(match self {
            Tool::Select | Tool::Crop => return None,
            Tool::Pen => ShapeKind::Pen,
            Tool::Line => ShapeKind::Line,
            Tool::Arrow => ShapeKind::Arrow,
            Tool::Rect => ShapeKind::Rect,
            Tool::Ellipse => ShapeKind::Ellipse,
            Tool::Highlighter => ShapeKind::Highlighter,
            Tool::Text => ShapeKind::Text,
            Tool::Step => ShapeKind::Step,
            Tool::Pixelate => ShapeKind::Pixelate,
        })
    }

    /// The settings value for "Starting tool", if this tool can be one.
    pub fn to_kind(self) -> Option<ToolKind> {
        Some(match self {
            Tool::Crop => return None,
            Tool::Select => ToolKind::Select,
            Tool::Pen => ToolKind::Pen,
            Tool::Line => ToolKind::Line,
            Tool::Arrow => ToolKind::Arrow,
            Tool::Rect => ToolKind::Rectangle,
            Tool::Ellipse => ToolKind::Ellipse,
            Tool::Highlighter => ToolKind::Highlighter,
            Tool::Text => ToolKind::Text,
            Tool::Step => ToolKind::Step,
            Tool::Pixelate => ToolKind::Pixelate,
        })
    }
}

impl From<ToolKind> for Tool {
    fn from(k: ToolKind) -> Self {
        match k {
            ToolKind::Select => Tool::Select,
            ToolKind::Pen => Tool::Pen,
            ToolKind::Line => Tool::Line,
            ToolKind::Arrow => Tool::Arrow,
            ToolKind::Rectangle => Tool::Rect,
            ToolKind::Ellipse => Tool::Ellipse,
            ToolKind::Highlighter => Tool::Highlighter,
            ToolKind::Text => Tool::Text,
            ToolKind::Step => Tool::Step,
            ToolKind::Pixelate => Tool::Pixelate,
        }
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn keys_are_unique_and_round_trip() {
        for t in Tool::ALL {
            assert_eq!(Tool::from_key(t.key()), Some(t));
            assert_eq!(Tool::from_key(t.key().to_ascii_uppercase()), Some(t));
            assert_eq!(Tool::from_id(t.id()), Some(t));
        }
        assert_eq!(Tool::from_key('x'), None);
    }

    #[test]
    fn settings_kinds_round_trip() {
        for t in Tool::CAPTURE {
            assert_eq!(Tool::from(t.to_kind().unwrap()), t);
        }
        assert_eq!(Tool::Crop.to_kind(), None);
    }
}
