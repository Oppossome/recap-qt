import QtQuick
import Recap

// A window's top bar (`.topbar` in shared.css): the logo and "Recap <name>", then the
// window's own items in the same row; `trailing` items sit at the right edge.
Rectangle {
    id: bar
    property string name
    default property alias leading: lead.data
    property alias trailing: trail.data
    readonly property real trailingWidth: trail.width

    width: parent.width
    height: 52
    z: 3
    color: Theme.panelSolid
    Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.line }

    Row {
        id: lead
        anchors.left: parent.left
        anchors.leftMargin: 14
        anchors.verticalCenter: parent.verticalCenter
        spacing: 10
        Logo { anchors.verticalCenter: parent.verticalCenter }
        Text {
            anchors.verticalCenter: parent.verticalCenter
            text: "Recap <font color='" + Theme.muted + "'>" + bar.name + "</font>"
            textFormat: Text.RichText
            color: Theme.text
            font.pixelSize: 14
            font.weight: Font.Bold
        }
    }

    Row {
        id: trail
        anchors.right: parent.right
        anchors.rightMargin: 14
        anchors.verticalCenter: parent.verticalCenter
        spacing: 8
    }
}
