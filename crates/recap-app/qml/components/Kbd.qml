import QtQuick
import Recap

// A key cap label (<kbd>).
Rectangle {
    property alias text: label.text
    implicitWidth: Math.max(18, label.implicitWidth + 10)
    implicitHeight: 18
    radius: 5
    color: Qt.rgba(1, 1, 1, 0.08)
    border.color: Theme.line2
    Text {
        id: label
        anchors.centerIn: parent
        color: Theme.muted
        font.family: Theme.mono
        font.pixelSize: 11
    }
}
