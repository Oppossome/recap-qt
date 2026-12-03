//! `AppSettings` QML singleton: the settings values that several screens share
//! (audio toggles, colour format, toasts). Reads and writes go through the one
//! [`recap_core::SettingsStore`].

use std::pin::Pin;

use cxx_qt::CxxQtType;
use cxx_qt_lib::QString;
use recap_core::settings::{ColourFormat, Settings};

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
        type AppSettings = super::AppSettingsRust;

        // Custom setters: writes go through the store, which validates them.
        fn set_system_audio(self: Pin<&mut AppSettings>, value: bool);
        fn set_microphone(self: Pin<&mut AppSettings>, value: bool);
        fn set_toasts(self: Pin<&mut AppSettings>, value: bool);
        fn set_colour_format(self: Pin<&mut AppSettings>, value: QString);

        /// Put every setting back to its default.
        #[qinvokable]
        fn reset_all(self: Pin<&mut AppSettings>);

        /// A change was refused; `message` is shown to the user as is.
        #[qsignal]
        fn rejected(self: Pin<&mut AppSettings>, message: QString);
    }

    impl cxx_qt::Initialize for AppSettings {}
}

pub struct AppSettingsRust {
    system_audio: bool,
    microphone: bool,
    toasts: bool,
    colour_format: QString,
    version: QString,
}

impl Default for AppSettingsRust {
    fn default() -> Self {
        Self {
            system_audio: false,
            microphone: false,
            toasts: false,
            colour_format: QString::default(),
            version: QString::from(env!("CARGO_PKG_VERSION")),
        }
    }
}

impl cxx_qt::Initialize for qobject::AppSettings {
    fn initialize(self: Pin<&mut Self>) {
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
        self.apply(|s| s.recording.system_audio = value);
    }

    fn set_microphone(self: Pin<&mut Self>, value: bool) {
        self.apply(|s| s.recording.microphone = value);
    }

    fn set_toasts(self: Pin<&mut Self>, value: bool) {
        self.apply(|s| s.general.toasts = value);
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
        self.apply(|s| s.text_colour.colour_format = format);
    }

    fn reset_all(self: Pin<&mut Self>) {
        context::get().settings.reset(None);
        self.refresh();
    }

    fn apply(mut self: Pin<&mut Self>, f: impl FnOnce(&mut Settings)) {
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
    }
}
