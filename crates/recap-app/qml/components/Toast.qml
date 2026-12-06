import QtQuick
import Recap

// Bottom-centre toast that confirms an action, hides after ~2.4 s (FEATURES › Shared).
Rectangle {
    id: root
    property string icon: "check"
    property color iconColor: Theme.green
    // Longer texts are elided in the middle.
    property real maxWidth: Infinity

    // A toast as the Rust side sends it: `tone` is "ok", "info" or "error".
    function say(text, icon, tone) {
        show(text, icon, tone === "error" ? Theme.red : tone === "info" ? Theme.amber : Theme.green)
    }

    function show(text, icon, color) {
        label.text = text
        root.icon = icon || "check"
        root.iconColor = color || Theme.green
        root.state = "shown"
        hideTimer.restart()
    }

    anchors.horizontalCenter: parent.horizontalCenter
    y: parent.height - height - 28
    width: Math.min(maxWidth, row.implicitWidth + 28)
    height: 38
    radius: 10
    color: Theme.panel
    border.color: Theme.line2
    opacity: 0
    visible: opacity > 0
    z: 100

    Row {
        id: row
        anchors.centerIn: parent
        spacing: 9
        Icon { name: root.icon; color: root.iconColor; size: 16; anchors.verticalCenter: parent.verticalCenter }
        Text {
            id: label
            width: Math.min(implicitWidth, root.maxWidth - 28 - 25)
            elide: Text.ElideMiddle
            color: Theme.text
            font.pixelSize: Theme.fontSize
            anchors.verticalCenter: parent.verticalCenter
        }
    }

    Timer { id: hideTimer; interval: Theme.toastMs; onTriggered: root.state = "" }

    states: State { name: "shown"; PropertyChanges { root.opacity: 1 } }
    transitions: Transition { NumberAnimation { property: "opacity"; duration: 160 } }
}
