import QtQuick
import Recap

// A section of the Settings window (`.sec`): tinted icon, title, Reset section, then its
// rows in one rounded group. Hidden when no row matches the search.
Column {
    id: sec
    property string sectionId
    // Title, icon and tint come from the window's list of sections (`SettingsWindow.nav`).
    readonly property var nav: Window.window && Window.window.navOf ? Window.window.navOf(sectionId) : null
    readonly property string title: nav ? nav.title : ""
    property bool resettable: true
    property alias note: noteText.text
    // Text to paste elsewhere (e.g. compositor config lines), shown under the note with Copy.
    property string code: ""
    default property alias rows: group.data

    signal codeCopied()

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
            color: sec.nav ? sec.nav.bg : Theme.accentSoft
            Icon { anchors.centerIn: parent; name: sec.nav ? sec.nav.icon : ""; color: sec.nav ? sec.nav.tint : Theme.accent2; size: 17 }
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
                onClicked: Window.window.resetSection(sec)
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
            linkColor: Theme.accent2
            onLinkActivated: (link) => Qt.openUrlExternally(link)
            HoverHandler {
                enabled: noteText.hoveredLink !== ""
                cursorShape: Qt.PointingHandCursor
            }
        }
    }

    Rectangle {
        visible: sec.code !== ""
        width: parent.width
        height: Math.max(codeText.implicitHeight, copyBtn.height) + 20
        radius: Theme.radiusSmall
        color: Theme.panelSolid
        border.color: Theme.line
        TextEdit {
            id: codeText
            x: 12; y: 10
            width: parent.width - copyBtn.width - 36
            text: sec.code
            readOnly: true
            selectByMouse: true
            color: Theme.text
            selectionColor: Theme.accent
            font.family: Theme.mono
            font.pixelSize: Theme.fontSmall
            wrapMode: TextEdit.WrapAnywhere
        }
        Btn {
            id: copyBtn
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 10
            iconName: "copy"
            text: "Copy"
            onClicked: {
                codeText.selectAll()
                codeText.copy()
                codeText.deselect()
                sec.codeCopied()
            }
        }
    }
}
