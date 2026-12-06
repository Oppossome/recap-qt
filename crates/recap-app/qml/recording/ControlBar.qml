import QtQuick
import QtQuick.Controls.Basic
import Recap

// The control bar while recording (`.recbar` in the mockup): dot and timer, size info,
// System and Mic with 5-bar meters (Mic mutes on click), Pause / Resume, Stop, Restart,
// Discard.
Rectangle {
    id: bar

    signal clickedBar()

    readonly property bool paused: Overlay.recPhase === "paused"
    readonly property bool saving: Overlay.recPhase === "saving"

    width: row.implicitWidth + 18
    height: 46
    radius: Theme.radius
    color: Theme.panel
    border.color: Theme.line

    // Any click gives the bar the keyboard (Space, Esc, Ctrl+Enter).
    MouseArea {
        anchors.fill: parent
        onPressed: (m) => { bar.clickedBar(); m.accepted = false }
    }

    component Sep: Rectangle {
        anchors.verticalCenter: parent.verticalCenter
        width: 1; height: 22
        color: Theme.line2
    }

    // Five bars, taller to the right; the top one turns amber at peak.
    component Meter: Row {
        id: meter
        property real level: 0
        property bool active: true
        spacing: 2
        height: 14
        Repeater {
            model: 5
            delegate: Rectangle {
                required property int index
                readonly property bool lit: meter.active && meter.level * 5 > index
                anchors.bottom: parent.bottom
                width: 3
                radius: 1
                height: lit ? 4 + index * 2.5 : 2
                color: !meter.active ? Theme.dim : lit && index >= 4 ? Theme.amber : Theme.green
                Behavior on height { NumberAnimation { duration: 60 } }
            }
        }
    }

    component AudioButton: AbstractButton {
        id: ab
        property bool on: true
        property string iconOn
        property string iconOff
        property real level: 0
        property string tip
        implicitWidth: abRow.implicitWidth + 16
        implicitHeight: 34
        hoverEnabled: true
        focusPolicy: Qt.NoFocus
        background: Rectangle { radius: Theme.radiusSmall; color: ab.hovered ? Theme.hover : "transparent" }
        contentItem: Item {
            Row {
                id: abRow
                anchors.centerIn: parent
                spacing: 6
                Icon { name: ab.on ? ab.iconOn : ab.iconOff; size: 17; color: ab.on ? Theme.text : Theme.dim; anchors.verticalCenter: parent.verticalCenter }
                Meter { level: ab.level; active: ab.on; anchors.verticalCenter: parent.verticalCenter }
            }
        }
        ToolTip.visible: hovered
        ToolTip.delay: 400
        ToolTip.text: tip
    }

    Row {
        id: row
        anchors.verticalCenter: parent.verticalCenter
        x: 12
        spacing: 4

        // Recording dot and timer (amber and blinking while paused).
        Row {
            anchors.verticalCenter: parent.verticalCenter
            spacing: 9
            width: Math.max(92, implicitWidth)
            Rectangle {
                id: dot
                anchors.verticalCenter: parent.verticalCenter
                width: 10; height: 10; radius: 5
                color: bar.paused ? Theme.amber : Theme.red
                Rectangle {
                    anchors.centerIn: parent
                    width: 18; height: 18; radius: 9
                    color: "transparent"
                    border.width: 4
                    border.color: bar.paused ? Qt.rgba(1, 176 / 255, 46 / 255, 0.2) : Qt.rgba(1, 77 / 255, 94 / 255, 0.2)
                }
                SequentialAnimation on opacity {
                    running: !bar.paused
                    loops: Animation.Infinite
                    NumberAnimation { to: 0.35; duration: 700; easing.type: Easing.InOutSine }
                    NumberAnimation { to: 1; duration: 700; easing.type: Easing.InOutSine }
                    onStopped: dot.opacity = 1
                }
            }
            Text {
                id: time
                anchors.verticalCenter: parent.verticalCenter
                text: Overlay.recTime
                color: bar.paused ? Theme.amber : Theme.text
                font.family: Theme.mono
                font.pixelSize: 14
                font.weight: Font.DemiBold
                SequentialAnimation on opacity {
                    running: bar.paused
                    loops: Animation.Infinite
                    PropertyAction { value: 0.35 }
                    PauseAnimation { duration: 500 }
                    PropertyAction { value: 1 }
                    PauseAnimation { duration: 500 }
                    onStopped: time.opacity = 1
                }
            }
        }

        Text {
            anchors.verticalCenter: parent.verticalCenter
            leftPadding: 6
            rightPadding: 6
            text: bar.saving ? "Saving…" : Overlay.recMeta
            color: Theme.dim
            font.family: Theme.mono
            font.pixelSize: 11
        }

        Sep {}

        AudioButton {
            anchors.verticalCenter: parent.verticalCenter
            on: Overlay.recSystem
            iconOn: "speaker"; iconOff: "speakerOff"
            level: Overlay.recLevelSystem
            tip: Overlay.recSystem ? "System audio · recording" : "System audio · off for this recording"
        }
        AudioButton {
            anchors.verticalCenter: parent.verticalCenter
            on: Overlay.recMic && !Overlay.recMicMuted
            iconOn: "mic"; iconOff: "micOff"
            level: Overlay.recLevelMic
            tip: !Overlay.recMic ? "Microphone · off for this recording"
                : Overlay.recMicMuted ? "Microphone muted · click to unmute" : "Microphone · click to mute"
            onClicked: Overlay.recordToggleMic()
        }

        Sep {}

        IconButton {
            anchors.verticalCenter: parent.verticalCenter
            enabled: !bar.saving
            iconName: bar.paused ? "play" : "pause"
            tip: bar.paused ? "Resume   Space" : "Pause   Space"
            onClicked: Overlay.recordTogglePause()
        }
        AbstractButton {
            id: stop
            anchors.verticalCenter: parent.verticalCenter
            enabled: !bar.saving
            implicitWidth: stopRow.implicitWidth + 25
            implicitHeight: 34
            hoverEnabled: true
            focusPolicy: Qt.NoFocus
            onClicked: Overlay.recordStop()
            background: Rectangle {
                radius: Theme.radiusSmall
                color: stop.hovered ? Qt.lighter(Theme.red, 1.08) : Theme.red
                opacity: stop.enabled ? 1 : 0.5
            }
            contentItem: Item {
                Row {
                    id: stopRow
                    anchors.centerIn: parent
                    spacing: 8
                    Rectangle { width: 11; height: 11; radius: 2; color: "white"; anchors.verticalCenter: parent.verticalCenter }
                    Text { text: "Stop"; color: "white"; font.weight: Font.DemiBold; anchors.verticalCenter: parent.verticalCenter }
                }
            }
            ToolTip.visible: hovered
            ToolTip.delay: 400
            ToolTip.text: "Stop & save   Ctrl+Enter"
        }

        Sep {}

        IconButton {
            anchors.verticalCenter: parent.verticalCenter
            enabled: !bar.saving
            iconName: "restart"
            tip: "Restart recording"
            onClicked: Overlay.recordRestart()
        }
        IconButton {
            anchors.verticalCenter: parent.verticalCenter
            enabled: !bar.saving
            iconName: "trash"
            iconColor: hovered ? Theme.danger : Theme.text
            tip: "Discard   Esc"
            onClicked: Overlay.recordDiscard()
        }
    }
}
