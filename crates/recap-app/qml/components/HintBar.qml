import QtQuick
import Recap

// The hint pill at the top centre of capture overlays (.hint in shared.css). Children are
// laid out in a row; use HintBar.Hint for "icon/key + text" pairs.
Rectangle {
    id: root
    default property alias content: row.data

    anchors.horizontalCenter: parent.horizontalCenter
    y: 18
    z: 50
    width: row.implicitWidth + 28
    height: 34
    radius: Theme.radius
    color: Theme.panel
    border.color: Theme.line

    Row {
        id: row
        anchors.centerIn: parent
        spacing: 14
    }

    component Hint: Row {
        property string icon: ""
        property string key: ""
        property string text: ""
        property bool strong: false
        spacing: 6
        Icon {
            visible: parent.icon !== ""
            name: parent.icon
            size: 16
            color: Theme.accent2
            anchors.verticalCenter: parent.verticalCenter
        }
        Kbd {
            visible: parent.key !== ""
            text: parent.key
            anchors.verticalCenter: parent.verticalCenter
        }
        Text {
            text: parent.text
            color: parent.strong ? Theme.text : Theme.muted
            font.pixelSize: 12
            font.weight: parent.strong ? Font.DemiBold : Font.Normal
            anchors.verticalCenter: parent.verticalCenter
        }
    }
}
