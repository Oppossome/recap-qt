import QtQuick
import Recap

// On / off switch (`.switch` in shared.css): a fixed 34 × 20 toggle.
Rectangle {
    id: sw
    property bool checked: false
    signal toggled(bool checked)

    width: 34; height: 20; radius: 10
    color: checked && enabled ? Theme.accent : Qt.rgba(1, 1, 1, 0.15)
    opacity: enabled ? 1 : 0.5
    Behavior on color { ColorAnimation { duration: 150 } }
    Rectangle {
        x: sw.checked ? 17 : 3; y: 3
        width: 14; height: 14; radius: 7
        color: "white"
        Behavior on x { NumberAnimation { duration: 150 } }
    }
    MouseArea {
        anchors.fill: parent
        cursorShape: Qt.PointingHandCursor
        onClicked: sw.toggled(!sw.checked)
    }
}
