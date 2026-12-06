//! `AppSettings` QML singleton: every setting, for the Settings window (07) and the screens
//! that share values with it (audio toggles, colour format, toasts). Reads and writes go
//! through the one [`recap_core::SettingsStore`]; changes from anywhere (another screen, a
//! reset) reach QML through the store's subscription.

use std::pin::Pin;

use cxx_qt::{CxxQtType, Threading};
use cxx_qt_lib::QString;
use recap_core::settings::{ColourFormat, Settings, SettingsSection, ShortcutAction};

use crate::context;

#[cxx_qt::bridge]
pub mod qobject {
    unsafe extern "C++" {
        include!("cxx-qt-lib/qstring.h");
        type QString = cxx_qt_lib::QString;
    }

    #[auto_cxx_name]
    extern "RustQt" {
        #[qobject]
        #[qml_element]
        #[qml_singleton]
        #[qproperty(bool, system_audio, READ, WRITE = set_system_audio, NOTIFY)]
        #[qproperty(bool, microphone, READ, WRITE = set_microphone, NOTIFY)]
        #[qproperty(bool, toasts, READ, WRITE = set_toasts, NOTIFY)]
        #[qproperty(QString, colour_format, READ, WRITE = set_colour_format, NOTIFY)]
        #[qproperty(QString, version, READ, CONSTANT)]
        /// Every setting as JSON, keyed like `settings.toml` (`general.launch_at_login`…).
        #[qproperty(QString, values, READ, NOTIFY)]
        /// `~/.config/recap/settings.toml`.
        #[qproperty(QString, settings_path, READ, CONSTANT)]
        /// Settings fixed by the system configuration (`managed.toml`), as a JSON list of
        /// dotted keys. The Settings window locks their rows; `set` refuses them.
        #[qproperty(QString, managed, READ, CONSTANT)]
        /// The keys the desktop bound through the portal, as JSON `{"record": "Meta+Shift+R", …}`
        /// (keyed like `shortcuts.*`; "" for none), or empty when Recap binds its own keys.
        #[qproperty(QString, system_shortcuts, READ, NOTIFY)]
        /// The desktop can open its own dialog for Recap's shortcuts.
        #[qproperty(bool, shortcuts_configurable, READ, NOTIFY)]
        /// Lines to add to the compositor's config where Recap cannot bind keys itself (the
        /// Flatpak on Sway), one binding per line; empty otherwise.
        #[qproperty(QString, manual_bindings, READ, NOTIFY)]
        type AppSettings = super::AppSettingsRust;

        // Custom setters: writes go through the store, which validates them.
        fn set_system_audio(self: Pin<&mut AppSettings>, value: bool);
        fn set_microphone(self: Pin<&mut AppSettings>, value: bool);
        fn set_toasts(self: Pin<&mut AppSettings>, value: bool);
        fn set_colour_format(self: Pin<&mut AppSettings>, value: QString);

        /// Set the setting at `path` (`files.jpg_quality`) to `json` (`92`, `"png"`, `true`).
        /// Returns the store's error message, or an empty string when it was taken.
        #[qinvokable]
        fn set(self: Pin<&mut AppSettings>, path: &QString, json: &QString) -> QString;
        /// Check a value without keeping it: the error message, or empty.
        #[qinvokable]
        fn check(self: &AppSettings, path: &QString, json: &QString) -> QString;
        /// Put one section (`general`, `quick_access`…) back to its defaults.
        #[qinvokable]
        fn reset_section(self: Pin<&mut AppSettings>, section: &QString);
        /// Put every setting back to its default.
        #[qinvokable]
        fn reset_all(self: Pin<&mut AppSettings>);
        /// `Screenshot 2026-12-02 14-32-07.png` for a pattern, or the error to show.
        #[qinvokable]
        fn pattern_preview(self: &AppSettings, pattern: &QString, ext: &QString) -> QString;
        /// Installed OCR languages as JSON `[["eng", "English"], …]`.
        #[qinvokable]
        fn languages(self: &AppSettings) -> QString;
        /// Write the settings file now (before opening it in an editor).
        #[qinvokable]
        fn write_file(self: &AppSettings) -> bool;
        /// `~/Pictures/Recap` for an absolute path (folder picker results).
        #[qinvokable]
        fn contract_path(self: &AppSettings, url: &QString) -> QString;
        /// `file:///home/me/Pictures/Recap` for `~/Pictures/Recap`.
        #[qinvokable]
        fn file_url(self: &AppSettings, path: &QString) -> QString;

        /// Open the desktop's shortcut dialog for Recap (portal desktops).
        #[qinvokable]
        fn configure_shortcuts(self: &AppSettings);

        /// A change was refused; `message` is shown to the user as is.
        #[qsignal]
        fn rejected(self: Pin<&mut AppSettings>, message: QString);
    }

    impl cxx_qt::Threading for AppSettings {}
    impl cxx_qt::Initialize for AppSettings {}
}

pub struct AppSettingsRust {
    system_audio: bool,
    microphone: bool,
    toasts: bool,
    colour_format: QString,
    version: QString,
    values: QString,
    settings_path: QString,
    managed: QString,
    system_shortcuts: QString,
    shortcuts_configurable: bool,
    manual_bindings: QString,
}

impl Default for AppSettingsRust {
    fn default() -> Self {
        Self {
            system_audio: false,
            microphone: false,
            toasts: false,
            colour_format: QString::default(),
            version: QString::from(env!("CARGO_PKG_VERSION")),
            values: QString::default(),
            settings_path: QString::default(),
            managed: QString::default(),
            system_shortcuts: QString::default(),
            shortcuts_configurable: false,
            manual_bindings: QString::default(),
        }
    }
}

impl cxx_qt::Initialize for qobject::AppSettings {
    fn initialize(mut self: Pin<&mut Self>) {
        let ctx = context::get();
        let path = ctx
            .settings
            .path()
            .map(recap_core::naming::contract_tilde)
            .unwrap_or_default();
        self.as_mut().rust_mut().settings_path = QString::from(&path);
        let managed: Vec<&str> = ctx.settings.managed().keys().collect();
        self.as_mut().rust_mut().managed =
            QString::from(&serde_json::to_string(&managed).unwrap_or_default());
        // Follow the store: the Capture menu, Settings window and resets all write to it.
        let thread = self.qt_thread();
        let mut rx = ctx.settings.subscribe();
        ctx.runtime.spawn(async move {
            while rx.changed().await.is_ok() {
                if thread.queue(|s| s.refresh()).is_err() {
                    break;
                }
            }
        });
        // And what the desktop bound (portal), which it may change on its own.
        let thread = self.qt_thread();
        let mut system = crate::shortcuts::system();
        ctx.runtime.spawn(async move {
            loop {
                let current = system.borrow_and_update().clone();
                if thread.queue(move |s| s.set_system(current)).is_err() {
                    break;
                }
                if system.changed().await.is_err() {
                    break;
                }
            }
        });
        // And the config lines to show where Recap cannot bind keys (Flatpak on Sway).
        let thread = self.qt_thread();
        let mut manual = crate::shortcuts::manual();
        ctx.runtime.spawn(async move {
            loop {
                let lines = QString::from(&manual.borrow_and_update().clone().unwrap_or_default());
                let update = move |mut s: Pin<&mut qobject::AppSettings>| {
                    if s.manual_bindings != lines {
                        s.as_mut().rust_mut().manual_bindings = lines;
                        s.as_mut().manual_bindings_changed();
                    }
                };
                if thread.queue(update).is_err() || manual.changed().await.is_err() {
                    break;
                }
            }
        });
        self.refresh();
    }
}

fn colour_format_id(f: ColourFormat) -> &'static str {
    match f {
        ColourFormat::Hex => "hex",
        ColourFormat::Rgb => "rgb",
        ColourFormat::Hsl => "hsl",
    }
}

impl qobject::AppSettings {
    fn set_system_audio(self: Pin<&mut Self>, value: bool) {
        self.apply_at("recording.system_audio", |s| {
            s.recording.system_audio = value;
        });
    }

    fn set_microphone(self: Pin<&mut Self>, value: bool) {
        self.apply_at("recording.microphone", |s| s.recording.microphone = value);
    }

    fn set_toasts(self: Pin<&mut Self>, value: bool) {
        self.apply_at("general.toasts", |s| s.general.toasts = value);
    }

    fn set_colour_format(self: Pin<&mut Self>, value: QString) {
        let format = match value.to_string().as_str() {
            "hex" => ColourFormat::Hex,
            "rgb" => ColourFormat::Rgb,
            "hsl" => ColourFormat::Hsl,
            other => {
                self.rejected(QString::from(&format!("Unknown colour format {other}")));
                return;
            }
        };
        self.apply_at("text_colour.colour_format", |s| {
            s.text_colour.colour_format = format;
        });
    }

    fn set(mut self: Pin<&mut Self>, path: &QString, json: &QString) -> QString {
        let store = &context::get().settings;
        if store.managed().covers(&path.to_string()) {
            return QString::from(MANAGED_MESSAGE);
        }
        let next = match with_value(&store.get(), &path.to_string(), &json.to_string()) {
            Ok(next) => next,
            Err(e) => return QString::from(&e),
        };
        match store.update(|s| *s = next) {
            Ok(changed) => {
                if changed {
                    self.as_mut().refresh();
                }
                QString::default()
            }
            Err(e) => QString::from(&clash_message(&path.to_string(), &e)),
        }
    }

    fn check(&self, path: &QString, json: &QString) -> QString {
        let current = context::get().settings.get();
        let checked = with_value(&current, &path.to_string(), &json.to_string())
            .and_then(|next| next.validate().map_err(|e| e.message));
        QString::from(checked.err().unwrap_or_default().as_str())
    }

    fn reset_section(mut self: Pin<&mut Self>, section: &QString) {
        let Some(section) = SettingsSection::from_id(&section.to_string()) else {
            return;
        };
        context::get().settings.reset(Some(section));
        self.as_mut().refresh();
    }

    fn reset_all(self: Pin<&mut Self>) {
        context::get().settings.reset(None);
        self.refresh();
    }

    fn pattern_preview(&self, pattern: &QString, ext: &QString) -> QString {
        let pattern = pattern.to_string();
        let text = match recap_core::naming::validate_pattern(&pattern) {
            Ok(()) => {
                let at = jiff::civil::date(2026, 12, 2).at(14, 32, 7, 0);
                format!(
                    "{}.{ext}",
                    recap_core::naming::expand_pattern(&pattern, at, 1)
                )
            }
            Err(e) => e.to_string(),
        };
        QString::from(&text)
    }

    fn languages(&self) -> QString {
        let mut codes = recap_ocr::installed_languages();
        // Chosen languages stay listed even if their data went missing.
        for code in &context::get().settings.get().text_colour.ocr_languages {
            if !codes.contains(code) {
                codes.push(code.clone());
            }
        }
        let mut list: Vec<[String; 2]> = codes
            .into_iter()
            .map(|c| {
                let name = recap_ocr::language_name(&c);
                [c, name]
            })
            .collect();
        // Named languages first (by name), then bare codes (scripts, variants).
        list.sort_by_key(|[c, n]| (c == n, n.to_lowercase()));
        QString::from(&serde_json::to_string(&list).unwrap_or_default())
    }

    fn write_file(&self) -> bool {
        context::get().settings.flush().is_ok()
    }

    fn contract_path(&self, url: &QString) -> QString {
        let url = cxx_qt_lib::QUrl::from(url);
        let local = url.to_local_file_or_default().to_string();
        let path = if local.is_empty() {
            url.to_string()
        } else {
            local
        };
        QString::from(&recap_core::naming::contract_tilde(std::path::Path::new(
            &path,
        )))
    }

    fn file_url(&self, path: &QString) -> QString {
        let path = recap_core::naming::expand_tilde(&path.to_string());
        QString::from(
            &cxx_qt_lib::QUrl::from_local_file(&QString::from(&*path.to_string_lossy()))
                .to_string(),
        )
    }

    fn configure_shortcuts(&self) {
        crate::shortcuts::configure();
    }

    fn set_system(mut self: Pin<&mut Self>, system: Option<crate::shortcuts::SystemShortcuts>) {
        let json = system.as_ref().map_or(String::new(), |s| {
            let map: serde_json::Map<String, serde_json::Value> = s
                .triggers
                .iter()
                .filter_map(|(a, t)| {
                    let key = serde_json::to_value(a).ok()?.as_str()?.to_owned();
                    Some((key, serde_json::Value::String(t.clone())))
                })
                .collect();
            serde_json::Value::Object(map).to_string()
        });
        let json = QString::from(&json);
        if self.system_shortcuts != json {
            self.as_mut().rust_mut().system_shortcuts = json;
            self.as_mut().system_shortcuts_changed();
        }
        let configurable = system.is_some_and(|s| s.configurable);
        if self.shortcuts_configurable != configurable {
            self.as_mut().rust_mut().shortcuts_configurable = configurable;
            self.as_mut().shortcuts_configurable_changed();
        }
    }

    /// Change the setting at `path` with `f`, unless the system configuration fixes it.
    fn apply_at(mut self: Pin<&mut Self>, path: &str, f: impl FnOnce(&mut Settings)) {
        if context::get().settings.managed().covers(path) {
            self.as_mut().rejected(QString::from(MANAGED_MESSAGE));
            return;
        }
        match context::get().settings.update(f) {
            Ok(true) => self.refresh(),
            Ok(false) => {}
            Err(e) => self.as_mut().rejected(QString::from(&e.message)),
        }
    }

    /// Copy the store's current values into the properties, notifying only what changed.
    fn refresh(mut self: Pin<&mut Self>) {
        let s = context::get().settings.get();

        if self.system_audio != s.recording.system_audio {
            self.as_mut().rust_mut().system_audio = s.recording.system_audio;
            self.as_mut().system_audio_changed();
        }
        if self.microphone != s.recording.microphone {
            self.as_mut().rust_mut().microphone = s.recording.microphone;
            self.as_mut().microphone_changed();
        }
        if self.toasts != s.general.toasts {
            self.as_mut().rust_mut().toasts = s.general.toasts;
            self.as_mut().toasts_changed();
        }
        let fmt = QString::from(colour_format_id(s.text_colour.colour_format));
        if self.colour_format != fmt {
            self.as_mut().rust_mut().colour_format = fmt;
            self.as_mut().colour_format_changed();
        }
        let values = QString::from(&serde_json::to_string(&*s).unwrap_or_default());
        if self.values != values {
            self.as_mut().rust_mut().values = values;
            self.as_mut().values_changed();
        }
    }
}

/// Shown when a change touches a setting from `managed.toml` (a NixOS or Home Manager
/// module, `programs.recap.settings`).
const MANAGED_MESSAGE: &str = "Set by your system configuration";

/// The store reports a duplicate shortcut on whichever action comes later ("Used by
/// Record" on `shortcuts.history`). Changing `path`, the user needs the other one named.
fn clash_message(path: &str, e: &recap_core::settings::Invalid) -> String {
    let action = |field: &str| -> Option<ShortcutAction> {
        let key = field.strip_prefix("shortcuts.")?;
        serde_json::from_value(serde_json::Value::String(key.to_owned())).ok()
    };
    match (action(path), action(&e.field)) {
        (Some(_), Some(other)) if e.field != path => format!("Used by {}", other.label()),
        _ => e.message.clone(),
    }
}

/// `settings` with the value at dotted `path` replaced by `json`. Errors are user-facing.
fn with_value(settings: &Settings, path: &str, json: &str) -> Result<Settings, String> {
    let value: serde_json::Value =
        serde_json::from_str(json).map_err(|e| format!("Not a value: {e}"))?;
    let mut tree = serde_json::to_value(settings).map_err(|e| e.to_string())?;
    let pointer = format!("/{}", path.replace('.', "/"));
    let slot = tree
        .pointer_mut(&pointer)
        .ok_or_else(|| format!("Unknown setting {path}"))?;
    *slot = value;
    serde_json::from_value(tree).map_err(|e| format!("Not a valid value for {path}: {e}"))
}

#[cfg(test)]
mod tests {
    use super::*;
    use recap_core::settings::{AutoDismiss, ToolKind};

    #[test]
    fn values_by_path() {
        let s = Settings::default();
        let s = with_value(&s, "files.jpg_quality", "80").unwrap();
        assert_eq!(s.files.jpg_quality, 80);
        let s = with_value(&s, "quick_access.auto_dismiss", "\"never\"").unwrap();
        assert_eq!(s.quick_access.auto_dismiss, AutoDismiss::Never);
        let s = with_value(&s, "annotation.tool", "\"pen\"").unwrap();
        assert_eq!(s.annotation.tool, ToolKind::Pen);
        let s = with_value(&s, "shortcuts.record", "\"\"").unwrap();
        assert_eq!(s.shortcuts.record, None, "an empty shortcut is unset");
        assert!(with_value(&s, "files.nope", "1").is_err());
        assert!(with_value(&s, "files.jpg_quality", "\"high\"").is_err());
    }

    #[test]
    fn clashes_name_the_other_action() {
        let s = Settings::default();
        // Record takes History's keys: the store flags History (it comes later).
        let next = with_value(&s, "shortcuts.record", "\"Super+Shift+H\"").unwrap();
        let e = next.validate().unwrap_err();
        assert_eq!(e.field, "shortcuts.history");
        assert_eq!(
            clash_message("shortcuts.record", &e),
            "Used by Open history"
        );
        // History takes Record's: flagged on History itself.
        let next = with_value(&s, "shortcuts.history", "\"Super+Shift+R\"").unwrap();
        let e = next.validate().unwrap_err();
        assert_eq!(clash_message("shortcuts.history", &e), "Used by Record");
    }

    #[test]
    fn json_round_trip_keeps_everything() {
        let s = Settings::default();
        let json = serde_json::to_string(&s).unwrap();
        let back: Settings = serde_json::from_str(&json).unwrap();
        assert_eq!(back, s);
    }
}
