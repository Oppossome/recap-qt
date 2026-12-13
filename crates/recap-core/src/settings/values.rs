//! The values of settings with a fixed set of choices, and the labels the UI shows.

use super::*;

/// Annotation tools that can be the starting tool. Crop is editor-only and not offered.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ToolKind {
    Select,
    Pen,
    Line,
    #[default]
    Arrow,
    Rectangle,
    Ellipse,
    Highlighter,
    Text,
    Step,
    Pixelate,
}

impl Choice for ToolKind {
    const CHOICES: &'static [(Self, &'static str)] = &[
        (ToolKind::Select, "Select"),
        (ToolKind::Pen, "Pen"),
        (ToolKind::Line, "Line"),
        (ToolKind::Arrow, "Arrow"),
        (ToolKind::Rectangle, "Rectangle"),
        (ToolKind::Ellipse, "Ellipse"),
        (ToolKind::Highlighter, "Highlighter"),
        (ToolKind::Text, "Text"),
        (ToolKind::Step, "Step counter"),
        (ToolKind::Pixelate, "Pixelate"),
    ];
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Stroke {
    Thin,
    #[default]
    Medium,
    Thick,
}

impl Choice for Stroke {
    const CHOICES: &'static [(Self, &'static str)] = &[
        (Stroke::Thin, "Thin"),
        (Stroke::Medium, "Medium"),
        (Stroke::Thick, "Thick"),
    ];
}

impl Stroke {
    /// Stroke width in units (FEATURES: Thin 2 / Medium 4 / Thick 8).
    pub const fn width(self) -> u32 {
        match self {
            Stroke::Thin => 2,
            Stroke::Medium => 4,
            Stroke::Thick => 8,
        }
    }
}

/// What `Enter` does in the capture tool (FEATURES › 07 › Capture).
#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum EnterAction {
    #[default]
    Copy,
    Save,
    CopyAndSave,
}

impl Choice for EnterAction {
    const CHOICES: &'static [(Self, &'static str)] = &[
        (EnterAction::Copy, "Copy"),
        (EnterAction::Save, "Save"),
        (EnterAction::CopyAndSave, "Copy & save"),
    ];
}

impl EnterAction {
    /// `(copy, save)`: what Enter and the Done buttons do.
    pub fn copy_save(self) -> (bool, bool) {
        match self {
            EnterAction::Copy => (true, false),
            EnterAction::Save => (false, true),
            EnterAction::CopyAndSave => (true, true),
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum AutoDismiss {
    Never,
    #[serde(rename = "5s")]
    S5,
    #[default]
    #[serde(rename = "10s")]
    S10,
    #[serde(rename = "30s")]
    S30,
}

impl Choice for AutoDismiss {
    const CHOICES: &'static [(Self, &'static str)] = &[
        (AutoDismiss::Never, "Never"),
        (AutoDismiss::S5, "5s"),
        (AutoDismiss::S10, "10s"),
        (AutoDismiss::S30, "30s"),
    ];
}

impl AutoDismiss {
    pub const fn duration(self) -> Option<Duration> {
        match self {
            AutoDismiss::Never => None,
            AutoDismiss::S5 => Some(Duration::from_secs(5)),
            AutoDismiss::S10 => Some(Duration::from_secs(10)),
            AutoDismiss::S30 => Some(Duration::from_secs(30)),
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum Corner {
    #[default]
    BottomLeft,
    BottomRight,
}

impl Choice for Corner {
    const CHOICES: &'static [(Self, &'static str)] = &[
        (Corner::BottomLeft, "Bottom left"),
        (Corner::BottomRight, "Bottom right"),
    ];
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum GifWidth {
    #[serde(rename = "480")]
    W480,
    #[default]
    #[serde(rename = "640")]
    W640,
    Full,
}

impl Choice for GifWidth {
    const CHOICES: &'static [(Self, &'static str)] = &[
        (GifWidth::W480, "480"),
        (GifWidth::W640, "640"),
        (GifWidth::Full, "Full"),
    ];
}

impl GifWidth {
    /// Target width, or `None` for the source width.
    pub const fn pixels(self) -> Option<u32> {
        match self {
            GifWidth::W480 => Some(480),
            GifWidth::W640 => Some(640),
            GifWidth::Full => None,
        }
    }

    /// Output width for a video `source` pixels wide: never wider than the video.
    pub fn for_source(self, source: u32) -> u32 {
        self.pixels().map_or(source, |w| w.min(source))
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ImageFormat {
    #[default]
    Png,
    Jpg,
}

impl Choice for ImageFormat {
    const CHOICES: &'static [(Self, &'static str)] =
        &[(ImageFormat::Png, "PNG"), (ImageFormat::Jpg, "JPG")];
}

impl ImageFormat {
    pub const fn extension(self) -> &'static str {
        match self {
            ImageFormat::Png => "png",
            ImageFormat::Jpg => "jpg",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq, Default, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ColourFormat {
    #[default]
    Hex,
    Rgb,
    Hsl,
}

impl Choice for ColourFormat {
    const CHOICES: &'static [(Self, &'static str)] = &[
        (ColourFormat::Hex, "HEX"),
        (ColourFormat::Rgb, "RGB"),
        (ColourFormat::Hsl, "HSL"),
    ];
}
