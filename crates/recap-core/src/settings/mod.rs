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

mod managed;
mod store;
mod values;

pub use managed::*;
pub use store::*;
pub use values::*;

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
        // A number from a fixed list (the same lists `choices` offers).
        let one_of = |field: &'static str, what: &str, list: &[u32], value: u32| {
            if list.contains(&value) {
                Ok(())
            } else {
                Err(Invalid::new(
                    field,
                    format!("{what} must be {}", list_text(list)),
                ))
            }
        };
        one_of(
            "recording.fps",
            "Frame rate",
            &RECORDING_FPS,
            self.recording.fps,
        )?;
        one_of(
            "quick_access.gif.fps",
            "GIF frame rate",
            &GIF_FPS,
            self.quick_access.gif.fps,
        )?;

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
        one_of(
            "history.limit",
            "History limit",
            &HISTORY_LIMITS,
            self.history.limit,
        )?;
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

#[cfg(test)]
mod tests;
