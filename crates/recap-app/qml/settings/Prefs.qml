pragma Singleton
import QtQuick
import Recap

// The settings, parsed once from AppSettings for every screen that reads them.
QtObject {
    // Every setting, keyed like settings.toml.
    readonly property var v: JSON.parse(AppSettings.values)
    // What each setting may be (`settings::choices`), keyed by dotted path.
    readonly property var choices: JSON.parse(AppSettings.choices)

    // Typed, so a change to another setting does not notify their readers.
    readonly property bool systemAudio: v.recording.system_audio
    readonly property bool microphone: v.recording.microphone
    readonly property string colourFormat: v.text_colour.colour_format
    readonly property int gifFps: v.quick_access.gif.fps
    readonly property string gifWidth: v.quick_access.gif.width
    readonly property bool gifLoop: v.quick_access.gif.loop_forever
    readonly property bool playOnHover: v.quick_access.play_on_hover

    // Set the setting at dotted `path`; a refusal shows as a toast (AppSettings.rejected).
    function set(path, value) {
        AppSettings.setOrReject(path, JSON.stringify(value))
    }
}
