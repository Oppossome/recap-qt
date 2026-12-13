//! Settings (FEATURES › 07) and the [`SettingsStore`] that owns them (architecture §04).
//!
//! One store, one writer path: every change goes through [`SettingsStore::update`], which
//! validates, commits, notifies subscribers and schedules a debounced, atomic write of
//! `settings.toml`.

use crate::sync::MutexExt;
use std::path::{Path, PathBuf};
use std::sync::mpsc;
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde::{Deserialize, Serialize};
use tokio::sync::watch;

use crate::naming::{self, PatternError};

/// Bumped when the on-disk format changes incompatibly.
pub const SETTINGS_VERSION: u32 = 1;

/// The 9-colour annotation palette (FEATURES › Annotation engine › Style).
pub const PALETTE: [&str; 9] = [
    "#ff4d5e", "#ff9f1a", "#ffd23f", "#3ddc97", "#3fa7ff", "#a66bff", "#ff6fae", "#ffffff",
    "#111318",
];

pub const RECORDING_FPS: [u32; 2] = [30, 60];
pub const GIF_FPS: [u32; 3] = [10, 15, 24];
pub const JPG_QUALITY: std::ops::RangeInclusive<u8> = 50..=100;
pub const HISTORY_LIMITS: [u32; 5] = [10, 25, 50, 100, 250];

/// A setting with a fixed set of values, each with the label the UI shows for it. The
/// Settings window and the other screens offer exactly these (see [`choices`]).
pub trait Choice: Sized + Copy + PartialEq + Serialize + 'static {
    const CHOICES: &'static [(Self, &'static str)];

    /// The value as `settings.toml` spells it (`"10s"`, `"bottom_left"`, `"640"`).
    fn id(self) -> String {
        match serde_json::to_value(self) {
            Ok(serde_json::Value::String(s)) => s,
            _ => unreachable!("choice values serialize as strings"),
        }
    }

    fn from_id(id: &str) -> Option<Self> {
        Self::CHOICES.iter().map(|(v, _)| *v).find(|v| v.id() == id)
    }
}

/// Every value the UI may offer for a setting, as JSON keyed by dotted path
/// (`"quick_access.gif.width": [{"v": "480", "l": "480"}, …]`), plus the annotation
/// `palette`, `stroke_widths` and the `shortcuts` actions (`shortcuts.<v>`).
/// [`Settings::validate`] accepts exactly these.
pub fn choices() -> serde_json::Value {
    use serde_json::{Value, json};
    fn options<T: Choice>() -> Value {
        T::CHOICES
            .iter()
            .map(|(v, l)| json!({ "v": v, "l": l }))
            .collect()
    }
    fn numbers(list: &[u32], suffix: &str) -> Value {
        list.iter()
            .map(|n| json!({ "v": n, "l": format!("{n}{suffix}") }))
            .collect()
    }
    json!({
        "capture.enter_action": options::<EnterAction>(),
        "annotation.tool": options::<ToolKind>(),
        "annotation.stroke": options::<Stroke>(),
        "recording.fps": numbers(&RECORDING_FPS, " fps"),
        "quick_access.auto_dismiss": options::<AutoDismiss>(),
        "quick_access.corner": options::<Corner>(),
        "quick_access.gif.fps": numbers(&GIF_FPS, ""),
        "quick_access.gif.width": options::<GifWidth>(),
        "files.editor_format": options::<ImageFormat>(),
        "files.jpg_quality": { "from": JPG_QUALITY.start(), "to": JPG_QUALITY.end() },
        "text_colour.colour_format": options::<ColourFormat>(),
        "history.limit": numbers(&HISTORY_LIMITS, ""),
        "palette": PALETTE,
        "shortcuts": ShortcutAction::ALL
            .iter()
            .map(|a| json!({ "v": a, "l": a.label() }))
            .collect::<Value>(),
        "stroke_widths": Stroke::CHOICES
            .iter()
            .map(|(s, l)| json!({ "v": s.width(), "l": l }))
            .collect::<Value>(),
    })
}

/// `"10, 15 or 24"`.
fn list_text(list: &[u32]) -> String {
    match list.split_last() {
        Some((last, [])) => last.to_string(),
        Some((last, rest)) => {
            let rest: Vec<String> = rest.iter().map(u32::to_string).collect();
            format!("{} or {last}", rest.join(", "))
        }
        None => String::new(),
    }
}

// ---------------------------------------------------------------------------------------------
// Value types
// ---------------------------------------------------------------------------------------------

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

// ---------------------------------------------------------------------------------------------
// Sections
// ---------------------------------------------------------------------------------------------

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct General {
    pub launch_at_login: bool,
    pub toasts: bool,
    /// Show an icon in the panel's system tray while the background service runs.
    pub tray_icon: bool,
}

impl Default for General {
    fn default() -> Self {
        Self {
            launch_at_login: true,
            toasts: true,
            tray_icon: true,
        }
    }
}

/// Global shortcuts. `None` = "Not set".
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Shortcuts {
    #[serde(with = "unset_as_empty")]
    pub capture_menu: Option<String>,
    #[serde(with = "unset_as_empty")]
    pub screenshot: Option<String>,
    #[serde(with = "unset_as_empty")]
    pub record: Option<String>,
    #[serde(with = "unset_as_empty")]
    pub scrolling_capture: Option<String>,
    #[serde(with = "unset_as_empty")]
    pub grab_text: Option<String>,
    #[serde(with = "unset_as_empty")]
    pub pick_colour: Option<String>,
    #[serde(with = "unset_as_empty")]
    pub history: Option<String>,
}

impl Default for Shortcuts {
    fn default() -> Self {
        Self {
            capture_menu: Some("Print".into()),
            screenshot: Some("Shift+Print".into()),
            record: Some("Super+Shift+R".into()),
            scrolling_capture: Some("Super+Shift+S".into()),
            grab_text: Some("Super+Shift+T".into()),
            pick_colour: Some("Super+Shift+C".into()),
            history: Some("Super+Shift+H".into()),
        }
    }
}

impl Shortcuts {
    /// The defaults on Windows (docs/03-windows §07). Windows keeps Win-key shortcuts for
    /// itself, and Snipping Tool or PowerToys hold most of the others, so Recap keeps to the
    /// Print key and leaves Pick colour, History and Scrolling capture unset (Snipping Tool
    /// holds `Win+Shift+S`).
    pub fn windows() -> Self {
        Self {
            capture_menu: Some("Print".into()),
            screenshot: Some("Shift+Print".into()),
            record: Some("Ctrl+Print".into()),
            scrolling_capture: None,
            grab_text: Some("Ctrl+Shift+Print".into()),
            pick_colour: None,
            history: None,
        }
    }
}

/// A global action that can have a shortcut.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum ShortcutAction {
    CaptureMenu,
    Screenshot,
    Record,
    ScrollingCapture,
    GrabText,
    PickColour,
    History,
}

impl ShortcutAction {
    pub const ALL: [ShortcutAction; 7] = [
        ShortcutAction::CaptureMenu,
        ShortcutAction::Screenshot,
        ShortcutAction::Record,
        ShortcutAction::ScrollingCapture,
        ShortcutAction::GrabText,
        ShortcutAction::PickColour,
        ShortcutAction::History,
    ];

    pub const fn label(self) -> &'static str {
        match self {
            ShortcutAction::CaptureMenu => "Open capture menu",
            ShortcutAction::Screenshot => "Screenshot",
            ShortcutAction::Record => "Record",
            ShortcutAction::ScrollingCapture => "Scrolling capture",
            ShortcutAction::GrabText => "Grab text",
            ShortcutAction::PickColour => "Pick colour",
            ShortcutAction::History => "Open history",
        }
    }
}

impl Shortcuts {
    pub fn get(&self, action: ShortcutAction) -> Option<&str> {
        self.slot(action).as_deref()
    }

    pub fn set(&mut self, action: ShortcutAction, value: Option<String>) {
        *self.slot_mut(action) = value;
    }

    fn slot(&self, action: ShortcutAction) -> &Option<String> {
        match action {
            ShortcutAction::CaptureMenu => &self.capture_menu,
            ShortcutAction::Screenshot => &self.screenshot,
            ShortcutAction::Record => &self.record,
            ShortcutAction::ScrollingCapture => &self.scrolling_capture,
            ShortcutAction::GrabText => &self.grab_text,
            ShortcutAction::PickColour => &self.pick_colour,
            ShortcutAction::History => &self.history,
        }
    }

    fn slot_mut(&mut self, action: ShortcutAction) -> &mut Option<String> {
        match action {
            ShortcutAction::CaptureMenu => &mut self.capture_menu,
            ShortcutAction::Screenshot => &mut self.screenshot,
            ShortcutAction::Record => &mut self.record,
            ShortcutAction::ScrollingCapture => &mut self.scrolling_capture,
            ShortcutAction::GrabText => &mut self.grab_text,
            ShortcutAction::PickColour => &mut self.pick_colour,
            ShortcutAction::History => &mut self.history,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct CaptureDefaults {
    pub window_snapping: bool,
    pub crosshair_guides: bool,
    pub enter_action: EnterAction,
}

impl Default for CaptureDefaults {
    fn default() -> Self {
        Self {
            window_snapping: true,
            crosshair_guides: true,
            enter_action: EnterAction::Copy,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct AnnotationDefaults {
    pub tool: ToolKind,
    /// `#rrggbb`.
    pub colour: String,
    pub stroke: Stroke,
    pub remember_last_used: bool,
}

impl Default for AnnotationDefaults {
    fn default() -> Self {
        Self {
            tool: ToolKind::Arrow,
            colour: PALETTE[0].into(),
            stroke: Stroke::Medium,
            remember_last_used: false,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct RecordingDefaults {
    pub system_audio: bool,
    pub microphone: bool,
    /// PipeWire node name, or `None` for the system default.
    pub microphone_device: Option<String>,
    pub fps: u32,
    pub countdown: bool,
}

impl Default for RecordingDefaults {
    fn default() -> Self {
        Self {
            system_audio: true,
            microphone: false,
            microphone_device: None,
            fps: 30,
            countdown: true,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct GifDefaults {
    pub fps: u32,
    pub width: GifWidth,
    pub loop_forever: bool,
}

impl Default for GifDefaults {
    fn default() -> Self {
        Self {
            fps: 15,
            width: GifWidth::W640,
            loop_forever: true,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct QuickAccess {
    pub show_after_capture: bool,
    pub auto_dismiss: AutoDismiss,
    pub corner: Corner,
    pub play_on_hover: bool,
    pub gif: GifDefaults,
}

/// Defaults that depend on the desktop Recap runs on. The app decides them at start-up and
/// opens its [`SettingsStore`] with them ([`SettingsStore::open_managed`]), so they are true
/// defaults: fields missing from `settings.toml` and Reset take them too. [`Settings::default`]
/// is the same everywhere, as if on a desktop with no such limits.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub struct DesktopDefaults {
    /// Quick access shows after each capture. Off where Recap cannot put it in its corner:
    /// GNOME on Wayland has no layer shell, so it would open in the middle of the screen.
    pub quick_access: bool,
    /// Shortcuts that leave Windows' own keys alone ([`Shortcuts::windows`]).
    pub windows_shortcuts: bool,
}

impl Default for DesktopDefaults {
    fn default() -> Self {
        Self {
            quick_access: true,
            windows_shortcuts: false,
        }
    }
}

impl DesktopDefaults {
    /// Every setting's default on this desktop.
    pub fn settings(self) -> Settings {
        let mut s = Settings::default();
        s.quick_access.show_after_capture = self.quick_access;
        if self.windows_shortcuts {
            s.shortcuts = Shortcuts::windows();
        }
        s
    }
}

impl Default for QuickAccess {
    fn default() -> Self {
        Self {
            show_after_capture: true,
            auto_dismiss: AutoDismiss::S10,
            corner: Corner::BottomLeft,
            play_on_hover: true,
            gif: GifDefaults::default(),
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Files {
    /// May start with `~`.
    pub screenshots_dir: String,
    pub recordings_dir: String,
    pub screenshot_pattern: String,
    pub recording_pattern: String,
    pub editor_format: ImageFormat,
    pub jpg_quality: u8,
}

impl Default for Files {
    fn default() -> Self {
        Self {
            screenshots_dir: naming::default_screenshots_dir(),
            recordings_dir: naming::default_recordings_dir(),
            screenshot_pattern: naming::DEFAULT_SCREENSHOT_PATTERN.into(),
            recording_pattern: naming::DEFAULT_RECORDING_PATTERN.into(),
            editor_format: ImageFormat::Png,
            jpg_quality: 92,
        }
    }
}

impl Files {
    pub fn screenshots_path(&self) -> PathBuf {
        naming::expand_tilde(&self.screenshots_dir)
    }

    pub fn recordings_path(&self) -> PathBuf {
        naming::expand_tilde(&self.recordings_dir)
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct TextColour {
    /// Tesseract language codes, e.g. `eng`.
    pub ocr_languages: Vec<String>,
    pub colour_format: ColourFormat,
}

impl Default for TextColour {
    fn default() -> Self {
        Self {
            ocr_languages: vec!["eng".into()],
            colour_format: ColourFormat::Hex,
        }
    }
}

#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct HistoryPrefs {
    pub limit: u32,
    pub keep_copied: bool,
}

impl Default for HistoryPrefs {
    fn default() -> Self {
        Self {
            limit: 50,
            keep_copied: true,
        }
    }
}

/// All settings: one sub-struct per section of the Settings window.
#[derive(Debug, Clone, PartialEq, Serialize, Deserialize)]
#[serde(default)]
pub struct Settings {
    pub version: u32,
    pub general: General,
    pub shortcuts: Shortcuts,
    pub capture: CaptureDefaults,
    pub annotation: AnnotationDefaults,
    pub recording: RecordingDefaults,
    pub quick_access: QuickAccess,
    pub files: Files,
    pub text_colour: TextColour,
    pub history: HistoryPrefs,
}

impl Default for Settings {
    fn default() -> Self {
        Self {
            version: SETTINGS_VERSION,
            general: General::default(),
            shortcuts: Shortcuts::default(),
            capture: CaptureDefaults::default(),
            annotation: AnnotationDefaults::default(),
            recording: RecordingDefaults::default(),
            quick_access: QuickAccess::default(),
            files: Files::default(),
            text_colour: TextColour::default(),
            history: HistoryPrefs::default(),
        }
    }
}

/// Sections of the Settings window, for "Reset section" and deep links.
#[derive(Debug, Clone, Copy, PartialEq, Eq, Hash, Serialize, Deserialize)]
#[serde(rename_all = "snake_case")]
pub enum SettingsSection {
    General,
    Shortcuts,
    Capture,
    Annotation,
    Recording,
    QuickAccess,
    Files,
    TextColour,
    History,
    About,
}

impl SettingsSection {
    pub const ALL: [SettingsSection; 10] = [
        SettingsSection::General,
        SettingsSection::Shortcuts,
        SettingsSection::Capture,
        SettingsSection::Annotation,
        SettingsSection::Recording,
        SettingsSection::QuickAccess,
        SettingsSection::Files,
        SettingsSection::TextColour,
        SettingsSection::History,
        SettingsSection::About,
    ];

    /// Identifier used on the command line and in QML (`quick-access`, `text-colour`…).
    pub const fn id(self) -> &'static str {
        match self {
            SettingsSection::General => "general",
            SettingsSection::Shortcuts => "shortcuts",
            SettingsSection::Capture => "capture",
            SettingsSection::Annotation => "annotation",
            SettingsSection::Recording => "recording",
            SettingsSection::QuickAccess => "quick-access",
            SettingsSection::Files => "files",
            SettingsSection::TextColour => "text-colour",
            SettingsSection::History => "history",
            SettingsSection::About => "about",
        }
    }

    pub fn from_id(id: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|s| s.id() == id)
    }
}

impl Settings {
    /// Put one section (or everything) back to `defaults`.
    pub fn reset(&mut self, section: Option<SettingsSection>, defaults: &Settings) {
        let d = defaults.clone();
        match section {
            None => *self = d,
            Some(SettingsSection::General) => self.general = d.general,
            Some(SettingsSection::Shortcuts) => self.shortcuts = d.shortcuts,
            Some(SettingsSection::Capture) => self.capture = d.capture,
            Some(SettingsSection::Annotation) => self.annotation = d.annotation,
            Some(SettingsSection::Recording) => self.recording = d.recording,
            Some(SettingsSection::QuickAccess) => self.quick_access = d.quick_access,
            Some(SettingsSection::Files) => self.files = d.files,
            Some(SettingsSection::TextColour) => self.text_colour = d.text_colour,
            Some(SettingsSection::History) => self.history = d.history,
            Some(SettingsSection::About) => {}
        }
    }

    /// Check every rule. The first problem is returned.
    pub fn validate(&self) -> Result<(), Invalid> {
        // Shortcuts: each well-formed, none used twice.
        let mut seen: Vec<(String, ShortcutAction)> = Vec::new();
        for action in ShortcutAction::ALL {
            let Some(s) = self.shortcuts.get(action) else {
                continue;
            };
            let norm = normalize_shortcut(s).map_err(|e| Invalid::shortcut(action, e))?;
            if let Some((_, other)) = seen.iter().find(|(k, _)| *k == norm) {
                return Err(Invalid::shortcut(
                    action,
                    format!("Used by {}", other.label()),
                ));
            }
            seen.push((norm, action));
        }

        if !is_hex_colour(&self.annotation.colour) {
            return Err(Invalid::new("annotation.colour", "Not a #rrggbb colour"));
        }
        if !RECORDING_FPS.contains(&self.recording.fps) {
            return Err(Invalid::new(
                "recording.fps",
                format!("Frame rate must be {}", list_text(&RECORDING_FPS)),
            ));
        }
        if !GIF_FPS.contains(&self.quick_access.gif.fps) {
            return Err(Invalid::new(
                "quick_access.gif.fps",
                format!("GIF frame rate must be {}", list_text(&GIF_FPS)),
            ));
        }

        let pattern = |field: &'static str, p: &str| {
            naming::validate_pattern(p)
                .map_err(|e: PatternError| Invalid::new(field, e.to_string()))
        };
        pattern("files.screenshot_pattern", &self.files.screenshot_pattern)?;
        pattern("files.recording_pattern", &self.files.recording_pattern)?;
        if self.files.screenshots_dir.trim().is_empty() {
            return Err(Invalid::new("files.screenshots_dir", "Choose a folder"));
        }
        if self.files.recordings_dir.trim().is_empty() {
            return Err(Invalid::new("files.recordings_dir", "Choose a folder"));
        }
        if !JPG_QUALITY.contains(&self.files.jpg_quality) {
            return Err(Invalid::new(
                "files.jpg_quality",
                format!(
                    "JPG quality must be between {} and {}",
                    JPG_QUALITY.start(),
                    JPG_QUALITY.end()
                ),
            ));
        }

        if self.text_colour.ocr_languages.is_empty() {
            return Err(Invalid::new(
                "text_colour.ocr_languages",
                "Choose at least one language",
            ));
        }
        if !HISTORY_LIMITS.contains(&self.history.limit) {
            return Err(Invalid::new(
                "history.limit",
                format!("History limit must be {}", list_text(&HISTORY_LIMITS)),
            ));
        }
        Ok(())
    }
}

impl Settings {
    /// A copy with the setting at dotted `path` (`files.jpg_quality`) set to `value`, as
    /// JSON. Not validated. Errors are user-facing.
    pub fn with_value(&self, path: &str, value: serde_json::Value) -> Result<Settings, Invalid> {
        let mut tree = serde_json::to_value(self).expect("settings serialize");
        let slot = tree
            .pointer_mut(&pointer(path))
            .ok_or_else(|| Invalid::new(path, format!("Unknown setting {path}")))?;
        *slot = value;
        serde_json::from_value(tree)
            .map_err(|e| Invalid::new(path, format!("Not a valid value for {path}: {e}")))
    }
}

/// Why the user cannot change a setting fixed by `managed.toml` (a NixOS or Home Manager
/// module, `programs.recap.settings`).
pub const MANAGED_MESSAGE: &str = "Set by your system configuration";

/// A rejected change. `field` is the dotted path (`files.jpg_quality`); `message` is shown
/// to the user as is.
#[derive(Debug, Clone, PartialEq, Eq, thiserror::Error)]
#[error("{field}: {message}")]
pub struct Invalid {
    pub field: String,
    pub message: String,
}

impl Invalid {
    pub fn new(field: impl Into<String>, message: impl Into<String>) -> Self {
        Self {
            field: field.into(),
            message: message.into(),
        }
    }

    fn shortcut(action: ShortcutAction, message: impl Into<String>) -> Self {
        Self::new(shortcut_path(action), message)
    }
}

fn is_hex_colour(s: &str) -> bool {
    s.len() == 7 && s.starts_with('#') && s[1..].chars().all(|c| c.is_ascii_hexdigit())
}

// ---------------------------------------------------------------------------------------------
// Shortcuts
// ---------------------------------------------------------------------------------------------

const MODIFIERS: [&str; 4] = ["Ctrl", "Alt", "Shift", "Super"];

/// Keys that may be bound without a modifier (FEATURES › 07 › Shortcut recorder).
fn is_lone_key(key: &str) -> bool {
    // Windows keeps F12 for debuggers, so RegisterHotKey must not take it alone.
    let last = if cfg!(windows) { 11 } else { 12 };
    matches!(key, "Print" | "Pause" | "ScrollLock" | "Insert")
        || key
            .strip_prefix('F')
            .and_then(|n| n.parse::<u8>().ok())
            .is_some_and(|n| (1..=last).contains(&n))
}

/// Parse `Super+Shift+R` into canonical form (modifiers in fixed order, then the key).
/// Errors carry the message the Settings window shows.
pub fn normalize_shortcut(s: &str) -> Result<String, String> {
    let parts: Vec<&str> = s.split('+').map(str::trim).collect();
    let (key, mods) = parts.split_last().ok_or("Press a key")?;
    if key.is_empty() || MODIFIERS.contains(key) {
        return Err("Press a key".into());
    }
    let mut have = [false; 4];
    for m in mods {
        let i = MODIFIERS
            .iter()
            .position(|x| x == m)
            .ok_or_else(|| format!("Unknown modifier {m}"))?;
        have[i] = true;
    }
    if !have.iter().any(|h| *h) && !is_lone_key(key) {
        return Err("Add Ctrl, Alt, Shift or Super".into());
    }
    let mut out: Vec<&str> = MODIFIERS
        .iter()
        .zip(have)
        .filter_map(|(m, h)| h.then_some(*m))
        .collect();
    out.push(key);
    Ok(out.join("+"))
}

// ---------------------------------------------------------------------------------------------
// Managed settings
// ---------------------------------------------------------------------------------------------

/// Settings fixed by the system configuration, e.g. a NixOS or Home Manager module
/// (architecture §04 › Settings store › Managed settings). Read from `recap/managed.toml` in
/// `$XDG_CONFIG_DIRS` and then `$XDG_CONFIG_HOME` ([`naming::managed_settings_files`]), later
/// files winning, and keyed like `settings.toml`. Its values beat the user's, the Settings
/// window cannot change them, and they are never written to `settings.toml`.
#[derive(Debug, Clone, Default, PartialEq)]
pub struct Managed {
    /// Dotted path (`files.jpg_quality`) → value, as JSON like the Settings bridge uses.
    values: Vec<(String, serde_json::Value)>,
}

impl Managed {
    /// Parse and check managed TOML: every key must be a known setting, and the values must
    /// be valid on their own. Errors name the first problem.
    pub fn from_toml(text: &str) -> Result<Self, String> {
        let table: toml::Table = toml::from_str(text).map_err(|e| e.message().to_owned())?;
        Self::from_table(table)
    }

    fn from_table(table: toml::Table) -> Result<Self, String> {
        let known = serde_json::to_value(Settings::default()).map_err(|e| e.to_string())?;
        let mut values = Vec::new();
        collect_leaves(String::new(), toml::Value::Table(table), &mut values);
        values.retain(|(path, _)| path != "version");
        for (path, _) in &values {
            match known.pointer(&pointer(path)) {
                Some(v) if !v.is_object() => {}
                _ => return Err(format!("{path}: not a Recap setting")),
            }
        }
        values.sort_by(|a, b| a.0.cmp(&b.0));
        let managed = Self { values };
        let on_defaults = managed.put(&Settings::default())?;
        on_defaults.validate().map_err(|e| e.to_string())?;
        Ok(managed)
    }

    /// Read `files` in order (missing ones are skipped), later ones winning key by key.
    /// On a problem nothing is managed and the error names the file.
    pub fn load(files: &[PathBuf]) -> Result<Self, String> {
        let mut merged = toml::Table::new();
        for file in files {
            let text = match std::fs::read_to_string(file) {
                Ok(t) => t,
                Err(e) if e.kind() == std::io::ErrorKind::NotFound => continue,
                Err(e) => return Err(format!("{}: {e}", file.display())),
            };
            let table: toml::Table = toml::from_str(&text)
                .map_err(|e| format!("{}: {}", file.display(), e.message()))?;
            merge_tables(&mut merged, table);
            Self::from_table(merged.clone()).map_err(|e| format!("{}: {e}", file.display()))?;
        }
        Self::from_table(merged)
    }

    pub fn is_empty(&self) -> bool {
        self.values.is_empty()
    }

    /// Dotted paths of every managed setting, sorted.
    pub fn keys(&self) -> impl Iterator<Item = &str> {
        self.values.iter().map(|(p, _)| p.as_str())
    }

    /// Whether changing `path` (a setting, or a whole section) would touch a managed value.
    pub fn covers(&self, path: &str) -> bool {
        let path = path.trim_end_matches('.');
        self.keys().any(|k| {
            k == path
                || k.strip_prefix(path).is_some_and(|r| r.starts_with('.'))
                || path.strip_prefix(k).is_some_and(|r| r.starts_with('.'))
        })
    }

    /// `settings` with the managed values put in. A user shortcut on the same keys as a
    /// managed one is cleared: the managed one has them.
    ///
    /// Cannot fail: [`from_table`](Self::from_table) only accepts values that fit their
    /// setting, and every setting has the same type in any `Settings`.
    pub fn apply(&self, settings: &Settings) -> Settings {
        self.put(settings)
            .expect("managed values were checked on load")
    }

    fn put(&self, settings: &Settings) -> Result<Settings, String> {
        let mut out = self.with_values(settings, |path| self.value(path).cloned())?;
        drop_clashing_shortcuts(&mut out, |a| self.covers(&shortcut_path(a)));
        Ok(out)
    }

    /// What goes on disk: `effective` with every managed value replaced by the user's own
    /// (`user`), so `settings.toml` never holds managed values. A restored user shortcut on
    /// keys the user has since given to another action is cleared.
    fn restore(&self, effective: &Settings, user: &Settings) -> Settings {
        let user = serde_json::to_value(user).expect("settings serialize");
        let mut out = self
            .with_values(effective, |path| user.pointer(&pointer(path)).cloned())
            .expect("values taken from a valid Settings fit it");
        drop_clashing_shortcuts(&mut out, |a| !self.covers(&shortcut_path(a)));
        out
    }

    fn value(&self, path: &str) -> Option<&serde_json::Value> {
        self.values.iter().find(|(p, _)| p == path).map(|(_, v)| v)
    }

    /// `settings` with each managed setting set to `value(path)` (left alone for `None`).
    fn with_values(
        &self,
        settings: &Settings,
        value: impl Fn(&str) -> Option<serde_json::Value>,
    ) -> Result<Settings, String> {
        if self.is_empty() {
            return Ok(settings.clone());
        }
        let mut tree = serde_json::to_value(settings).map_err(|e| e.to_string())?;
        for (path, _) in &self.values {
            if let (Some(slot), Some(v)) = (tree.pointer_mut(&pointer(path)), value(path)) {
                *slot = v;
            }
        }
        serde_json::from_value(tree).map_err(|e| format!("managed settings: {e}"))
    }
}

fn pointer(path: &str) -> String {
    format!("/{}", path.replace('.', "/"))
}

/// `shortcuts.grab_text`: the field in [`Shortcuts`], as serde names it.
fn shortcut_path(action: ShortcutAction) -> String {
    match serde_json::to_value(action) {
        Ok(serde_json::Value::String(key)) => format!("shortcuts.{key}"),
        _ => unreachable!("actions serialize as strings"),
    }
}

/// Flatten a TOML tree into dotted leaf paths. Arrays are values, not tables.
fn collect_leaves(prefix: String, value: toml::Value, out: &mut Vec<(String, serde_json::Value)>) {
    match value {
        toml::Value::Table(t) => {
            for (k, v) in t {
                let path = if prefix.is_empty() {
                    k
                } else {
                    format!("{prefix}.{k}")
                };
                collect_leaves(path, v, out);
            }
        }
        v => {
            let json = serde_json::to_value(&v).unwrap_or(serde_json::Value::Null);
            out.push((prefix, json));
        }
    }
}

/// `over` into `base`, key by key: tables merge, anything else is replaced.
fn merge_tables(base: &mut toml::Table, over: toml::Table) {
    for (k, v) in over {
        match (base.get_mut(&k), v) {
            (Some(toml::Value::Table(b)), toml::Value::Table(o)) => merge_tables(b, o),
            (_, v) => {
                base.insert(k, v);
            }
        }
    }
}

/// Clear every shortcut not `kept` that uses the same keys as a `kept` one.
fn drop_clashing_shortcuts(s: &mut Settings, kept: impl Fn(ShortcutAction) -> bool) {
    let norm = |s: &Settings, a| s.shortcuts.get(a).and_then(|k| normalize_shortcut(k).ok());
    let taken: Vec<String> = ShortcutAction::ALL
        .into_iter()
        .filter(|a| kept(*a))
        .filter_map(|a| norm(s, a))
        .collect();
    for a in ShortcutAction::ALL {
        if !kept(a) && norm(s, a).is_some_and(|k| taken.contains(&k)) {
            s.shortcuts.set(a, None);
        }
    }
}

// ---------------------------------------------------------------------------------------------
// Store
// ---------------------------------------------------------------------------------------------

/// What happened while loading settings from disk.
#[derive(Debug, Clone, PartialEq, Eq)]
pub enum LoadOutcome {
    /// File read and valid.
    Loaded,
    /// No file yet: defaults.
    Missing,
    /// File unreadable or invalid: defaults are used and the broken file was kept at `backup`.
    Broken { reason: String, backup: PathBuf },
}

/// The single owner of the settings (architecture §04 › Settings store).
pub struct SettingsStore {
    tx: watch::Sender<Arc<Settings>>,
    /// What Reset and missing fields go back to (see [`DesktopDefaults`]).
    defaults: Arc<Settings>,
    /// Serialises `update`/`reset` so read-modify-write cannot interleave.
    write_lock: Mutex<()>,
    persist: Option<Persister>,
    disk: DiskView,
}

/// Turns the settings in effect into what `settings.toml` holds: the user's own values
/// where managed ones are in effect.
#[derive(Clone, Default)]
struct DiskView {
    managed: Arc<Managed>,
    /// The user's values for the managed settings (as loaded, then reset with the rest).
    user: Arc<Mutex<Settings>>,
}

impl DiskView {
    fn of(&self, effective: &Settings) -> Settings {
        let user = self.user.locked();
        self.managed.restore(effective, &user)
    }
}

impl SettingsStore {
    /// An in-memory store with defaults; nothing is written to disk.
    pub fn in_memory() -> Self {
        Self::with_settings(Settings::default())
    }

    pub fn with_settings(settings: Settings) -> Self {
        let (tx, _) = watch::channel(Arc::new(settings));
        Self {
            tx,
            defaults: Arc::new(Settings::default()),
            write_lock: Mutex::new(()),
            persist: None,
            disk: DiskView::default(),
        }
    }

    /// Load `path` (see [`LoadOutcome`]) and write every later change back to it,
    /// debounced by `debounce` (architecture: ~300 ms).
    pub fn open(path: impl Into<PathBuf>, debounce: Duration) -> (Self, LoadOutcome) {
        Self::open_managed(
            path,
            Managed::default(),
            DesktopDefaults::default(),
            debounce,
        )
    }

    /// [`open`](Self::open) with `managed` settings in effect over the file's, and the
    /// `desktop`'s defaults.
    pub fn open_managed(
        path: impl Into<PathBuf>,
        managed: Managed,
        desktop: DesktopDefaults,
        debounce: Duration,
    ) -> (Self, LoadOutcome) {
        let path = path.into();
        let defaults = desktop.settings();
        let (user, outcome) = load_file(&path, &defaults);
        // Both layers are valid on their own, every rule but shortcut uniqueness is per
        // setting, and `apply` clears clashing shortcuts: the result is valid too.
        let effective = managed.apply(&user);
        debug_assert_eq!(effective.validate(), Ok(()));
        let mut store = Self::with_settings(effective);
        store.defaults = Arc::new(defaults);
        store.disk = DiskView {
            managed: Arc::new(managed),
            user: Arc::new(Mutex::new(user)),
        };
        let saved = store.get();
        store.persist = Some(Persister::spawn(
            path,
            debounce,
            store.tx.subscribe(),
            saved,
            store.disk.clone(),
        ));
        (store, outcome)
    }

    /// The settings the system configuration fixes (empty when none).
    pub fn managed(&self) -> &Managed {
        &self.disk.managed
    }

    /// A cheap snapshot.
    pub fn get(&self) -> Arc<Settings> {
        self.tx.borrow().clone()
    }

    /// Change settings: `f` edits a copy, which is validated and then committed.
    /// On error nothing changes. Returns whether anything actually changed. Managed
    /// settings keep their values whatever `f` does.
    pub fn update(&self, f: impl FnOnce(&mut Settings)) -> Result<bool, Invalid> {
        self.try_update(|s| {
            f(s);
            Ok(())
        })
    }

    /// [`update`](Self::update) where `f` may refuse the change.
    fn try_update(
        &self,
        f: impl FnOnce(&mut Settings) -> Result<(), Invalid>,
    ) -> Result<bool, Invalid> {
        let _guard = self.write_lock.locked();
        let mut next = (*self.get()).clone();
        f(&mut next)?;
        next.version = SETTINGS_VERSION;
        let next = self.disk.managed.apply(&next);
        next.validate()?;
        Ok(self.commit(next))
    }

    /// Set the setting at dotted `path` to `value` (JSON), as the Settings window does.
    /// Refuses managed settings. A shortcut on keys another action has is refused with
    /// that action named, whichever of the two the store checks first.
    pub fn set(&self, path: &str, value: serde_json::Value) -> Result<bool, Invalid> {
        if self.managed().covers(path) {
            return Err(Invalid::new(path, MANAGED_MESSAGE));
        }
        let shortcut_at = |field: &str| {
            ShortcutAction::ALL
                .into_iter()
                .find(|a| shortcut_path(*a) == field)
        };
        self.try_update(|s| {
            *s = s.with_value(path, value)?;
            Ok(())
        })
        .map_err(|e| match (shortcut_at(path), shortcut_at(&e.field)) {
            (Some(_), Some(other)) if e.field != path => {
                Invalid::new(path, format!("Used by {}", other.label()))
            }
            _ => e,
        })
    }

    /// Reset a section, or everything with `None`. Managed settings keep their values; the
    /// user's own values for them are reset too.
    pub fn reset(&self, section: Option<SettingsSection>) {
        let _guard = self.write_lock.locked();
        let mut next = (*self.get()).clone();
        next.reset(section, &self.defaults);
        self.disk.user.locked().reset(section, &self.defaults);
        self.commit(self.disk.managed.apply(&next));
    }

    pub fn subscribe(&self) -> watch::Receiver<Arc<Settings>> {
        self.tx.subscribe()
    }

    /// Write changes that are not on disk yet (e.g. on quit). No-op for in-memory stores
    /// and when nothing changed since the file was read or last written.
    pub fn flush(&self) -> std::io::Result<()> {
        let Some(p) = &self.persist else {
            return Ok(());
        };
        let current = self.get();
        let mut saved = p.saved.locked();
        if **saved == *current {
            return Ok(());
        }
        save_file(&p.path, &self.disk.of(&current))?;
        *saved = current;
        Ok(())
    }

    pub fn path(&self) -> Option<&Path> {
        self.persist.as_ref().map(|p| p.path.as_path())
    }

    fn commit(&self, next: Settings) -> bool {
        self.tx.send_if_modified(|cur| {
            if **cur == next {
                false
            } else {
                *cur = Arc::new(next);
                true
            }
        })
    }
}

impl Drop for SettingsStore {
    fn drop(&mut self) {
        if let Some(p) = self.persist.take() {
            p.stop();
        }
    }
}

/// Background writer: waits for changes, then writes once nothing changed for `debounce`.
struct Persister {
    path: PathBuf,
    /// What the file holds (as read, or as last written).
    saved: Arc<Mutex<Arc<Settings>>>,
    stop_tx: mpsc::Sender<()>,
    thread: Option<std::thread::JoinHandle<()>>,
}

impl Persister {
    fn spawn(
        path: PathBuf,
        debounce: Duration,
        mut rx: watch::Receiver<Arc<Settings>>,
        saved: Arc<Settings>,
        disk: DiskView,
    ) -> Self {
        let saved = Arc::new(Mutex::new(saved));
        let thread_saved = saved.clone();
        // The watch channel is async; bridge it to a blocking loop with a tiny poll.
        let (stop_tx, stop_rx) = mpsc::channel::<()>();
        let thread_path = path.clone();
        let poll = debounce
            .min(Duration::from_millis(50))
            .max(Duration::from_millis(5));
        let thread = std::thread::Builder::new()
            .name("recap-settings-writer".into())
            .spawn(move || {
                let mut dirty_since: Option<std::time::Instant> = None;
                loop {
                    let stopping = match stop_rx.recv_timeout(poll) {
                        Ok(()) | Err(mpsc::RecvTimeoutError::Disconnected) => true,
                        Err(mpsc::RecvTimeoutError::Timeout) => false,
                    };
                    if rx.has_changed().unwrap_or(false) {
                        rx.borrow_and_update();
                        dirty_since = Some(std::time::Instant::now());
                    }
                    let due = dirty_since.is_some_and(|t| t.elapsed() >= debounce);
                    if dirty_since.is_some() && (due || stopping) {
                        let snapshot = rx.borrow().clone();
                        let mut saved = thread_saved.locked();
                        if **saved != *snapshot {
                            match save_file(&thread_path, &disk.of(&snapshot)) {
                                Ok(()) => *saved = snapshot,
                                Err(e) => eprintln!("recap: could not save settings: {e}"),
                            }
                        }
                        dirty_since = None;
                    }
                    if stopping {
                        break;
                    }
                }
            })
            .expect("spawn settings writer");
        Self {
            path,
            saved,
            stop_tx,
            thread: Some(thread),
        }
    }

    fn stop(mut self) {
        let _ = self.stop_tx.send(());
        if let Some(t) = self.thread.take() {
            let _ = t.join();
        }
    }
}

/// Settings from `path`; fields it leaves out, and everything when it is missing or broken,
/// come from `defaults`.
fn load_file(path: &Path, defaults: &Settings) -> (Settings, LoadOutcome) {
    let text = match std::fs::read_to_string(path) {
        Ok(t) => t,
        Err(e) if e.kind() == std::io::ErrorKind::NotFound => {
            return (defaults.clone(), LoadOutcome::Missing);
        }
        Err(e) => return broken(path, e.to_string(), defaults),
    };
    let parsed = toml::from_str::<toml::Table>(&text).and_then(|file| {
        let mut tree = toml::Table::try_from(defaults).expect("settings serialize");
        merge_tables(&mut tree, file);
        toml::Value::Table(tree).try_into::<Settings>()
    });
    match parsed {
        Ok(s) if s.version > SETTINGS_VERSION => broken(
            path,
            format!("written by a newer Recap (version {})", s.version),
            defaults,
        ),
        Ok(s) => match s.validate() {
            Ok(()) => (s, LoadOutcome::Loaded),
            Err(e) => broken(path, e.to_string(), defaults),
        },
        Err(e) => broken(path, e.message().to_owned(), defaults),
    }
}

fn broken(path: &Path, reason: String, defaults: &Settings) -> (Settings, LoadOutcome) {
    let backup = path.with_extension("toml.bak");
    let _ = std::fs::copy(path, &backup);
    (defaults.clone(), LoadOutcome::Broken { reason, backup })
}

/// Atomic write: temp file in the same directory, then rename.
fn save_file(path: &Path, settings: &Settings) -> std::io::Result<()> {
    let text = toml::to_string_pretty(settings).map_err(std::io::Error::other)?;
    crate::fsutil::write_atomic(path, text.as_bytes())
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn values_by_path() {
        use serde_json::json;
        let s = Settings::default();
        let s = s.with_value("files.jpg_quality", json!(80)).unwrap();
        assert_eq!(s.files.jpg_quality, 80);
        let s = s
            .with_value("quick_access.auto_dismiss", json!("never"))
            .unwrap();
        assert_eq!(s.quick_access.auto_dismiss, AutoDismiss::Never);
        let s = s.with_value("annotation.tool", json!("pen")).unwrap();
        assert_eq!(s.annotation.tool, ToolKind::Pen);
        let s = s.with_value("shortcuts.record", json!("")).unwrap();
        assert_eq!(s.shortcuts.record, None, "an empty shortcut is unset");
        assert!(s.with_value("files.nope", json!(1)).is_err());
        assert!(s.with_value("files.jpg_quality", json!("high")).is_err());
    }

    #[test]
    fn clashes_name_the_other_action() {
        use serde_json::json;
        let store = SettingsStore::in_memory();
        // Record takes History's keys: the store flags History (it comes later).
        let e = store
            .set("shortcuts.record", json!("Super+Shift+H"))
            .unwrap_err();
        assert_eq!(
            (e.field.as_str(), e.message.as_str()),
            ("shortcuts.record", "Used by Open history")
        );
        // History takes Record's: flagged on History itself.
        let e = store
            .set("shortcuts.history", json!("Super+Shift+R"))
            .unwrap_err();
        assert_eq!(e.message, "Used by Record");
        assert_eq!(*store.get(), Settings::default(), "nothing changed");
    }

    #[test]
    fn json_round_trip_keeps_everything() {
        let s = Settings::default();
        let back: Settings = serde_json::from_str(&serde_json::to_string(&s).unwrap()).unwrap();
        assert_eq!(back, s);
    }

    /// Everything the UI offers is a value the store accepts.
    #[test]
    fn every_offered_choice_validates() {
        let all = choices();
        let defaults = serde_json::to_value(Settings::default()).unwrap();
        for (path, options) in all.as_object().unwrap() {
            let Some(list) = options.as_array() else {
                continue;
            };
            if defaults
                .pointer(&pointer(path))
                .is_none_or(|v| v.is_object())
            {
                continue; // palette, stroke_widths, shortcuts: lists, not one setting's values
            }
            for option in list {
                let mut tree = defaults.clone();
                *tree.pointer_mut(&pointer(path)).unwrap() = option["v"].clone();
                let s: Settings = serde_json::from_value(tree)
                    .unwrap_or_else(|e| panic!("{path} = {}: {e}", option["v"]));
                assert!(
                    s.validate().is_ok(),
                    "{path} = {} is offered but rejected",
                    option["v"]
                );
            }
        }
        let jpg = &all["files.jpg_quality"];
        assert_eq!(jpg["from"], *JPG_QUALITY.start());
        assert_eq!(jpg["to"], *JPG_QUALITY.end());
    }

    #[test]
    fn values_outside_the_choices_are_rejected() {
        let mut s = Settings::default();
        s.quick_access.gif.fps = 30;
        assert_eq!(
            s.validate().unwrap_err().message,
            "GIF frame rate must be 10, 15 or 24"
        );
        let mut s = Settings::default();
        s.history.limit = 20;
        assert_eq!(
            s.validate().unwrap_err().message,
            "History limit must be 10, 25, 50, 100 or 250"
        );
    }

    #[test]
    fn defaults_match_features() {
        let s = Settings::default();
        assert!(s.validate().is_ok());
        assert_eq!(s.shortcuts.capture_menu.as_deref(), Some("Print"));
        assert_eq!(s.annotation.colour, "#ff4d5e");
        assert_eq!(s.annotation.stroke.width(), 4);
        assert!(s.recording.system_audio && !s.recording.microphone);
        assert_eq!(
            s.quick_access.auto_dismiss.duration(),
            Some(Duration::from_secs(10))
        );
        assert_eq!(s.quick_access.gif.fps, 15);
        assert_eq!(s.files.jpg_quality, 92);
        assert_eq!(s.history.limit, 50);
    }

    #[test]
    fn shortcut_rules() {
        assert_eq!(
            normalize_shortcut("Shift+Super+R").unwrap(),
            "Shift+Super+R"
        );
        assert_eq!(
            normalize_shortcut("Super+Shift+R").unwrap(),
            "Shift+Super+R"
        );
        assert_eq!(normalize_shortcut("Print").unwrap(), "Print");
        assert_eq!(normalize_shortcut("F11").unwrap(), "F11");
        // Windows keeps F12 alone for debuggers.
        assert_eq!(normalize_shortcut("F12").is_ok(), !cfg!(windows));
        assert_eq!(normalize_shortcut("Ctrl+F12").unwrap(), "Ctrl+F12");
        assert!(normalize_shortcut("F13").is_err());
        assert!(normalize_shortcut("R").is_err());
        assert!(normalize_shortcut("Ctrl+Shift").is_err());
        assert!(normalize_shortcut("Hyper+R").is_err());
    }

    #[test]
    fn duplicate_shortcut_rejected() {
        let store = SettingsStore::in_memory();
        let err = store
            .update(|s| s.shortcuts.record = Some("Shift+Super+T".into()))
            .unwrap_err();
        assert_eq!(err.field, "shortcuts.grab_text");
        assert_eq!(err.message, "Used by Record");
        // Nothing changed.
        assert_eq!(
            store.get().shortcuts.record.as_deref(),
            Some("Super+Shift+R")
        );
    }

    #[test]
    fn validation_rules() {
        let store = SettingsStore::in_memory();
        assert!(store.update(|s| s.files.jpg_quality = 49).is_err());
        assert!(
            store
                .update(|s| s.files.screenshot_pattern = "a/b".into())
                .is_err()
        );
        assert!(
            store
                .update(|s| s.files.recording_pattern = "".into())
                .is_err()
        );
        assert!(
            store
                .update(|s| s.text_colour.ocr_languages.clear())
                .is_err()
        );
        assert!(store.update(|s| s.history.limit = 7).is_err());
        assert!(
            store
                .update(|s| s.annotation.colour = "red".into())
                .is_err()
        );
        assert_eq!(store.update(|s| s.files.jpg_quality = 80), Ok(true));
        assert_eq!(store.update(|s| s.files.jpg_quality = 80), Ok(false));
    }

    #[test]
    fn subscribers_see_changes() {
        let store = SettingsStore::in_memory();
        let mut rx = store.subscribe();
        store.update(|s| s.recording.microphone = true).unwrap();
        assert!(rx.has_changed().unwrap());
        assert!(rx.borrow_and_update().recording.microphone);
    }

    #[test]
    fn reset_section_only() {
        let store = SettingsStore::in_memory();
        store
            .update(|s| {
                s.recording.microphone = true;
                s.general.toasts = false;
            })
            .unwrap();
        store.reset(Some(SettingsSection::Recording));
        assert!(!store.get().recording.microphone);
        assert!(!store.get().general.toasts);
        store.reset(None);
        assert_eq!(*store.get(), Settings::default());
    }

    #[test]
    fn toml_round_trip() {
        let mut s = Settings::default();
        s.quick_access.auto_dismiss = AutoDismiss::Never;
        s.quick_access.gif.width = GifWidth::Full;
        s.shortcuts.history = None;
        let text = toml::to_string_pretty(&s).unwrap();
        assert!(text.contains("auto_dismiss = \"never\""));
        assert_eq!(toml::from_str::<Settings>(&text).unwrap(), s);
    }

    #[test]
    fn partial_file_fills_defaults() {
        let s: Settings = toml::from_str("[general]\ntoasts = false\n").unwrap();
        assert!(!s.general.toasts);
        assert!(s.general.launch_at_login);
        assert!(s.general.tray_icon);
        assert_eq!(s.history.limit, 50);
    }

    #[test]
    fn desktop_defaults_fill_missing_fields_and_reset() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("settings.toml");
        let no_quick_access = DesktopDefaults {
            quick_access: false,
            ..DesktopDefaults::default()
        };
        let open = || {
            SettingsStore::open_managed(
                &path,
                Managed::default(),
                no_quick_access,
                Duration::from_millis(20),
            )
            .0
        };

        // No file: the desktop's defaults.
        let store = open();
        assert!(!store.get().quick_access.show_after_capture);
        drop(store);

        // A file without the field takes the desktop's default; one with it keeps its own.
        std::fs::write(&path, "[quick_access]\ncorner = \"bottom_right\"\n").unwrap();
        let store = open();
        assert!(!store.get().quick_access.show_after_capture);
        assert_eq!(store.get().quick_access.corner, Corner::BottomRight);
        drop(store);
        std::fs::write(&path, "[quick_access]\nshow_after_capture = true\n").unwrap();
        let store = open();
        assert!(store.get().quick_access.show_after_capture);

        // Reset goes back to the desktop's default, not the generic one.
        store.reset(Some(SettingsSection::QuickAccess));
        assert!(!store.get().quick_access.show_after_capture);
        assert!(Settings::default().quick_access.show_after_capture);
    }

    #[test]
    fn windows_shortcuts_are_valid_and_fill_missing_ones() {
        let windows = DesktopDefaults {
            windows_shortcuts: true,
            ..DesktopDefaults::default()
        };
        let s = windows.settings();
        assert_eq!(s.validate(), Ok(()));
        for a in ShortcutAction::ALL {
            if let Some(k) = s.shortcuts.get(a) {
                assert_eq!(
                    normalize_shortcut(k).as_deref(),
                    Ok(k),
                    "{a:?} is canonical"
                );
                assert!(!k.contains("Super"), "{a:?}: Windows keeps Win keys");
            }
        }

        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("settings.toml");
        std::fs::write(&path, "[shortcuts]\nhistory = \"Ctrl+Alt+H\"\n").unwrap();
        let (store, _) =
            SettingsStore::open_managed(&path, Managed::default(), windows, Duration::ZERO);
        let got = &store.get().shortcuts;
        assert_eq!(got.record.as_deref(), Some("Ctrl+Print"));
        assert_eq!(got.history.as_deref(), Some("Ctrl+Alt+H"));
        assert_eq!(got.pick_colour, None);
    }

    #[test]
    fn open_missing_broken_and_persist() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("recap/settings.toml");

        let (store, outcome) = SettingsStore::open(&path, Duration::from_millis(20));
        assert_eq!(outcome, LoadOutcome::Missing);
        store.update(|s| s.files.jpg_quality = 77).unwrap();
        drop(store); // flushes
        let (store, outcome) = SettingsStore::open(&path, Duration::from_millis(20));
        assert_eq!(outcome, LoadOutcome::Loaded);
        assert_eq!(store.get().files.jpg_quality, 77);
        drop(store);

        std::fs::write(&path, "this is = = not toml").unwrap();
        let (store, outcome) = SettingsStore::open(&path, Duration::from_millis(20));
        assert!(matches!(outcome, LoadOutcome::Broken { .. }));
        assert_eq!(*store.get(), Settings::default());
        assert!(path.with_extension("toml.bak").exists());

        std::fs::write(&path, "[files]\njpg_quality = 3\n").unwrap();
        let (_, outcome) = SettingsStore::open(&path, Duration::from_millis(20));
        assert!(matches!(outcome, LoadOutcome::Broken { reason, .. } if reason.contains("JPG")));
    }

    #[test]
    fn flush_writes_only_changes() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("settings.toml");
        // Long debounce: only `flush` can write.
        let (store, _) = SettingsStore::open(&path, Duration::from_secs(60));
        store.flush().unwrap();
        assert!(!path.exists(), "nothing changed, nothing written");
        store.update(|s| s.general.toasts = false).unwrap();
        store.flush().unwrap();
        assert!(
            std::fs::read_to_string(&path)
                .unwrap()
                .contains("toasts = false")
        );
        std::fs::write(&path, "version = 1\n").unwrap();
        store.flush().unwrap();
        assert_eq!(
            std::fs::read_to_string(&path).unwrap(),
            "version = 1\n",
            "already saved"
        );
    }

    #[test]
    fn debounced_write_happens() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("settings.toml");
        let (store, _) = SettingsStore::open(&path, Duration::from_millis(30));
        store.update(|s| s.general.toasts = false).unwrap();
        let deadline = std::time::Instant::now() + Duration::from_secs(3);
        while !path.exists() && std::time::Instant::now() < deadline {
            std::thread::sleep(Duration::from_millis(10));
        }
        let text = std::fs::read_to_string(&path).unwrap();
        assert!(text.contains("toasts = false"));
    }

    #[test]
    fn managed_parses_and_checks() {
        let m = Managed::from_toml(
            "version = 1\n[files]\njpg_quality = 80\n[quick_access.gif]\nfps = 10\n\
             [text_colour]\nocr_languages = [\"eng\", \"deu\"]\n",
        )
        .unwrap();
        assert_eq!(
            m.keys().collect::<Vec<_>>(),
            [
                "files.jpg_quality",
                "quick_access.gif.fps",
                "text_colour.ocr_languages"
            ],
            "leaves only, arrays are values, version is not managed"
        );
        let s = m.apply(&Settings::default());
        assert_eq!(s.files.jpg_quality, 80);
        assert_eq!(s.quick_access.gif.fps, 10);
        assert_eq!(s.text_colour.ocr_languages, ["eng", "deu"]);

        let err = |t: &str| Managed::from_toml(t).unwrap_err();
        assert!(
            err("[files]\njpg_qualty = 80\n").contains("files.jpg_qualty: not a Recap setting")
        );
        assert!(err("files = 3\n").contains("files: not a Recap setting"));
        assert!(err("[files]\njpg_quality = \"high\"\n").contains("managed settings"));
        assert!(err("[files]\njpg_quality = 3\n").contains("JPG quality"));
        assert!(!err("[files\n").is_empty());
    }

    #[test]
    fn readme_nix_example_is_valid() {
        // README › Installing › Settings from Nix. Not in the package's build sandbox,
        // which leaves docs out; CI's test job runs this on the full checkout.
        let path = concat!(env!("CARGO_MANIFEST_DIR"), "/../../README.md");
        let Ok(readme) = std::fs::read_to_string(path) else {
            eprintln!("skipped: no README.md next to the crates");
            return;
        };
        // The `settings = { … };` block: `a.b = v;` lines are TOML dotted keys once the
        // `;` goes and Nix lists get commas.
        let block = readme
            .split("  settings = {\n")
            .nth(1)
            .and_then(|rest| rest.split("  };").next())
            .expect("README has a programs.recap.settings example");
        let toml: String = block
            .lines()
            .map(|l| l.trim().trim_end_matches(';').replace("\" \"", "\", \"") + "\n")
            .collect();
        let m = Managed::from_toml(&toml).unwrap_or_else(|e| panic!("{e}\n{toml}"));
        assert_eq!(
            m.keys().count(),
            block.lines().filter(|l| l.contains('=')).count()
        );
        assert!(Managed::from_toml("[recording]\nfps = 45\n").is_err());
    }

    #[test]
    fn managed_covers_settings_and_sections() {
        let m = Managed::from_toml("[quick_access.gif]\nfps = 10\n").unwrap();
        assert!(m.covers("quick_access.gif.fps"));
        assert!(m.covers("quick_access.gif"));
        assert!(m.covers("quick_access"));
        assert!(!m.covers("quick_access.gif.width"));
        assert!(!m.covers("quick_access.g"), "whole path segments only");
        assert!(!Managed::default().covers("files"));
    }

    #[test]
    fn managed_shortcut_takes_its_keys() {
        // capture_menu is Print by default; a managed Screenshot on Print takes it.
        let m = Managed::from_toml("[shortcuts]\nscreenshot = \"Print\"\n").unwrap();
        let s = m.apply(&Settings::default());
        assert_eq!(s.shortcuts.screenshot.as_deref(), Some("Print"));
        assert_eq!(s.shortcuts.capture_menu, None);
        assert!(s.validate().is_ok());
    }

    #[test]
    fn later_managed_files_win() {
        let dir = tempfile::tempdir().unwrap();
        let system = dir.path().join("system.toml");
        let user = dir.path().join("user.toml");
        std::fs::write(
            &system,
            "[files]\njpg_quality = 60\neditor_format = \"jpg\"\n",
        )
        .unwrap();
        std::fs::write(&user, "[files]\njpg_quality = 90\n").unwrap();
        let missing = dir.path().join("missing.toml");
        let m = Managed::load(&[system.clone(), missing, user]).unwrap();
        let s = m.apply(&Settings::default());
        assert_eq!(s.files.jpg_quality, 90);
        assert_eq!(s.files.editor_format, ImageFormat::Jpg);

        std::fs::write(&system, "[files]\nnope = 1\n").unwrap();
        let e = Managed::load(&[system]).unwrap_err();
        assert!(e.contains("system.toml") && e.contains("files.nope"), "{e}");
    }

    #[test]
    fn managed_values_win_but_are_not_saved() {
        let dir = tempfile::tempdir().unwrap();
        let path = dir.path().join("settings.toml");
        std::fs::write(&path, "[files]\njpg_quality = 77\n").unwrap();
        let m =
            Managed::from_toml("[files]\njpg_quality = 60\n[shortcuts]\nscreenshot = \"Print\"\n")
                .unwrap();
        let (store, outcome) = SettingsStore::open_managed(
            &path,
            m.clone(),
            DesktopDefaults::default(),
            Duration::from_secs(60),
        );
        assert_eq!(outcome, LoadOutcome::Loaded);
        assert_eq!(store.get().files.jpg_quality, 60);
        assert!(store.managed().covers("files.jpg_quality"));
        let e = store
            .set("files.jpg_quality", serde_json::json!(99))
            .unwrap_err();
        assert_eq!(e.message, MANAGED_MESSAGE);

        // The user cannot change a managed value; other changes go through.
        store
            .update(|s| {
                s.files.jpg_quality = 99;
                s.general.toasts = false;
                // Free in effect (Screenshot is on Print), but the user's own Screenshot
                // keys on disk: that one is cleared when written.
                s.shortcuts.capture_menu = Some("Shift+Print".into());
            })
            .unwrap();
        assert_eq!(store.get().files.jpg_quality, 60);
        assert!(!store.get().general.toasts);
        store.flush().unwrap();

        let on_disk: Settings = toml::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap();
        assert_eq!(
            on_disk.files.jpg_quality, 77,
            "the user's own value stays on disk"
        );
        assert!(!on_disk.general.toasts);
        assert_eq!(
            on_disk.shortcuts.capture_menu.as_deref(),
            Some("Shift+Print")
        );
        assert_eq!(
            on_disk.shortcuts.screenshot, None,
            "the clashing user shortcut is cleared"
        );
        assert!(on_disk.validate().is_ok());

        // Reset keeps managed values in effect and resets the user's own.
        store.reset(Some(SettingsSection::Files));
        assert_eq!(store.get().files.jpg_quality, 60);
        store.update(|s| s.general.toasts = true).unwrap();
        store.flush().unwrap();
        let on_disk: Settings = toml::from_str(&std::fs::read_to_string(&path).unwrap()).unwrap();
        assert_eq!(on_disk.files.jpg_quality, Files::default().jpg_quality);
        drop(store);

        // Without the managed layer the user's settings come back.
        let (store, _) = SettingsStore::open(&path, Duration::from_secs(60));
        assert_eq!(store.get().files.jpg_quality, Files::default().jpg_quality);
        assert!(!store.managed().covers("files"));
    }
}

/// Unset shortcuts are written as `""` so they survive a reload (a missing key would
/// fall back to the default).
mod unset_as_empty {
    use serde::{Deserialize, Deserializer, Serializer};

    pub fn serialize<S: Serializer>(v: &Option<String>, s: S) -> Result<S::Ok, S::Error> {
        s.serialize_str(v.as_deref().unwrap_or(""))
    }

    pub fn deserialize<'de, D: Deserializer<'de>>(d: D) -> Result<Option<String>, D::Error> {
        let s = String::deserialize(d)?;
        Ok((!s.trim().is_empty()).then_some(s))
    }
}
