import QtQuick
import Recap

// A section of the Settings window (`.sec`): tinted icon, title, Reset section, then its
// rows in one rounded group. Hidden when no row matches the search.
Column {
    id: sec
    property string sectionId
    property string title
    property string iconName
    property color tint: Theme.accent2
    property color tintBg: Theme.accentSoft
    property bool resettable: true
    property alias note: noteText.text
    default property alias rows: group.data

    signal resetRequested()

    readonly property bool anyVisible: {
        // Rows only (a Repeater is a child too).
        for (let i = 0; i < group.children.length; i++) {
            const c = group.children[i]
            if (c.matches !== undefined && c.visible) return true
        }
        return false
    }

    visible: anyVisible
    onVisibleChanged: if (Window.window && Window.window.sectionShown) Window.window.sectionShown(sectionId, visible)
    width: parent ? parent.width : 0
    spacing: 10
    bottomPadding: 34

    Item {
        width: parent.width
        height: 30
        Rectangle {
            id: ic
            width: 30; height: 30; radius: 9
            color: sec.tintBg
            Icon { anchors.centerIn: parent; name: sec.iconName; color: sec.tint; size: 17 }
        }
        Text {
            anchors.left: ic.right
            anchors.leftMargin: 10
            anchors.verticalCenter: parent.verticalCenter
            text: sec.title
            color: Theme.text
            font.pixelSize: 16
            font.weight: Font.DemiBold
        }
        Rectangle {
            visible: sec.resettable
            anchors.right: parent.right
            anchors.verticalCenter: parent.verticalCenter
            width: resetLabel.implicitWidth + 12
            height: 24
            radius: 6
            color: resetMouse.containsMouse ? Theme.hover : "transparent"
            Text {
                id: resetLabel
                anchors.centerIn: parent
                text: "Reset section"
                color: resetMouse.containsMouse ? Theme.text : Theme.dim
                font.pixelSize: Theme.fontSmall
            }
            MouseArea {
                id: resetMouse
                anchors.fill: parent
                hoverEnabled: true
                cursorShape: Qt.PointingHandCursor
                onClicked: sec.resetRequested()
            }
        }
    }

    Rectangle {
        width: parent.width
        height: group.height
        radius: Theme.radius
        color: Theme.panelSolid
        border.color: Theme.line
        Column {
            id: group
            width: parent.width
            property string sectionTitle: sec.title
        }
    }

    Row {
        visible: noteText.text !== ""
        width: parent.width
        leftPadding: 4
        topPadding: 0
        spacing: 8
        Icon { name: "info"; size: 15; color: Theme.dim; y: 1 }
        Text {
            id: noteText
            width: parent.width - 30
            color: Theme.dim
            font.pixelSize: Theme.fontSmall
            textFormat: Text.StyledText
            wrapMode: Text.Wrap
            lineHeight: 1.3
        }
    }
}
