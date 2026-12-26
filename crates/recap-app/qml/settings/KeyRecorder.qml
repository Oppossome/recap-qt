import QtQuick
import QtQuick.Controls.Basic
import Recap

// Shortcut recorder (`.keyrec`, FEATURES › 07 › Shortcut recorder). Click, then press the
// keys: held modifiers show while pressing; Backspace/Delete clears, Esc or clicking
// elsewhere cancels. The store rejects a shortcut another action uses ("Used by …").
// Where the desktop owns the keys (`managed`) it only shows them.
AbstractButton {
    id: rec
    property string combo            // current value, "" = Not set
    property bool recording: false
    property string held: ""         // live display while recording
    property string clash: ""        // "Used by …", shown briefly
    property string clashCombo: ""
    // The desktop owns the keys (GlobalShortcuts portal): show what it bound; a click asks
    // to change them there instead of recording.
    property bool managed: false
    signal configureRequested()
    // A combination was pressed; the window stores it, and calls showClash() if refused.
    signal chosen(string combo)
    signal cleared()

    implicitWidth: Math.max(150, keysRow.implicitWidth + 20)
    implicitHeight: 30
    hoverEnabled: true
    // Reachable with Tab; Space or Enter starts recording.
    focusPolicy: Qt.StrongFocus
    activeFocusOnTab: true

    onClicked: {
        if (managed) { configureRequested(); return }
        recording = true; held = ""; forceActiveFocus()
    }
    onActiveFocusChanged: if (!activeFocus) recording = false
    // Recap's own global shortcuts would swallow the keys: release them meanwhile.
    onRecordingChanged: Daemon.pauseShortcuts(recording)
    Component.onDestruction: if (recording) Daemon.pauseShortcuts(false)

    function showClash(message, value) {
        clash = message
        clashCombo = value
        recording = false
        clashTimer.restart()
    }
    Timer { id: clashTimer; interval: 2200; onTriggered: { rec.clash = ""; rec.clashCombo = "" } }

    readonly property var modNames: [[Qt.MetaModifier, "Super"], [Qt.ControlModifier, "Ctrl"],
                                     [Qt.AltModifier, "Alt"], [Qt.ShiftModifier, "Shift"]]
    function mods(m) {
        return modNames.filter(p => m & p[0]).map(p => p[1])
    }
    function keyName(e) {
        const k = e.key
        if (k >= Qt.Key_A && k <= Qt.Key_Z) return String.fromCharCode(k)
        if (k >= Qt.Key_0 && k <= Qt.Key_9) return String.fromCharCode(k)
        if (k >= Qt.Key_F1 && k <= Qt.Key_F24) return "F" + (k - Qt.Key_F1 + 1)
        const named = {}
        named[Qt.Key_Print] = "Print"; named[Qt.Key_SysReq] = "Print"
        named[Qt.Key_Pause] = "Pause"; named[Qt.Key_ScrollLock] = "ScrollLock"
        named[Qt.Key_Insert] = "Insert"; named[Qt.Key_Space] = "Space"
        named[Qt.Key_Home] = "Home"; named[Qt.Key_End] = "End"
        named[Qt.Key_PageUp] = "Page_Up"; named[Qt.Key_PageDown] = "Page_Down"
        named[Qt.Key_Left] = "Left"; named[Qt.Key_Right] = "Right"
        named[Qt.Key_Up] = "Up"; named[Qt.Key_Down] = "Down"
        named[Qt.Key_Tab] = "Tab"; named[Qt.Key_Return] = "Return"
        if (named[k]) return named[k]
        const t = e.text.toUpperCase()
        return t.length === 1 && t.trim() !== "" ? t : ""
    }
    readonly property var lone: ["Print", "Pause", "ScrollLock", "Insert"]
    // Settings stores `Super` everywhere; Windows calls it Win, and keeps F12 alone for
    // debuggers (settings.rs › is_lone_key).
    readonly property bool windows: Qt.platform.os === "windows"
    readonly property string superName: windows ? "Win" : "Super"
    readonly property string needMods: "Add Ctrl, Alt, Shift or " + superName
    readonly property var loneF: windows ? /^F([1-9]|1[01])$/ : /^F([1-9]|1[0-2])$/

    Keys.onPressed: (e) => {
        if (!recording) {
            if (e.key === Qt.Key_Return || e.key === Qt.Key_Enter) { clicked(); e.accepted = true }
            return
        }
        e.accepted = true
        const m = mods(e.modifiers)
        if (e.key === Qt.Key_Escape && m.length === 0) { recording = false; return }
        if ((e.key === Qt.Key_Backspace || e.key === Qt.Key_Delete) && m.length === 0) {
            recording = false
            rec.cleared()
            return
        }
        if ([Qt.Key_Shift, Qt.Key_Control, Qt.Key_Alt, Qt.Key_Meta, Qt.Key_Super_L,
             Qt.Key_Super_R, Qt.Key_AltGr].indexOf(e.key) >= 0) {
            held = m.length ? m.join("+") + "+…" : ""
            return
        }
        const key = keyName(e)
        if (key === "") return
        const isLone = lone.indexOf(key) >= 0 || loneF.test(key)
        if (m.length === 0 && !isLone) { held = needMods; return }
        recording = false
        rec.chosen(m.concat([key]).join("+"))
    }
    Keys.onReleased: (e) => {
        if (!recording) return
        const m = mods(e.modifiers)
        if (held !== needMods)
            held = m.length ? m.join("+") + "+…" : ""
        e.accepted = true
    }

    background: Rectangle {
        radius: 7
        color: rec.recording ? Theme.accentSoft : Theme.panel2
        border.color: rec.recording ? Theme.accent
            : rec.clash !== "" ? Theme.amber
            : rec.visualFocus ? Theme.accent2
            : rec.hovered ? Qt.rgba(1, 1, 1, 0.25) : Theme.line2
    }
    contentItem: Item {
        Row {
            id: keysRow
            anchors.centerIn: parent
            spacing: 4
            readonly property string shown: rec.clash !== "" ? rec.clashCombo
                : rec.recording ? rec.held : rec.combo
            readonly property bool plain: rec.recording && (rec.held === "" || rec.held.indexOf(" ") >= 0)
            Text {
                visible: keysRow.plain || (!rec.recording && rec.combo === "" && rec.clash === "")
                anchors.verticalCenter: parent.verticalCenter
                text: rec.recording ? (rec.held === "" ? "Press keys…" : rec.held) : "Not set"
                color: rec.recording ? Theme.accent2 : Theme.dim
                font.family: Theme.mono
                font.pixelSize: 12
            }
            Repeater {
                // Keys joined by "+"; alternatives the desktop reports ("Meta+S, Print") by "or".
                model: {
                    if (keysRow.plain || keysRow.shown === "") return []
                    const out = []
                    keysRow.shown.split(", ").forEach((group, g) => {
                        if (g > 0) out.push({ sep: "or" })
                        group.split("+").forEach((key, i) => {
                            if (i > 0) out.push({ sep: "+" })
                            out.push({ key: key })
                        })
                    })
                    return out
                }
                delegate: Item {
                    required property var modelData
                    width: modelData.sep !== undefined ? sepText.implicitWidth : cap.implicitWidth
                    height: 18
                    anchors.verticalCenter: parent ? parent.verticalCenter : undefined
                    Text {
                        id: sepText
                        visible: modelData.sep !== undefined
                        anchors.verticalCenter: parent.verticalCenter
                        text: modelData.sep || ""
                        color: Theme.dim
                        font.family: modelData.sep === "+" ? Theme.mono : Theme.sans
                        font.pixelSize: 12
                    }
                    Kbd {
                        id: cap
                        visible: modelData.key !== undefined && modelData.key !== "…"
                        text: modelData.key === "Super" ? rec.superName : (modelData.key || "")
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    Text {
                        visible: modelData.key === "…"
                        anchors.verticalCenter: parent.verticalCenter
                        text: "…"
                        color: Theme.accent2
                    }
                }
            }
        }
    }
}
