import QtQuick
import QtQuick.Controls.Basic
import Recap

// The floating toolbar under the selection (FEATURES › 02 › Toolbar): annotation tools,
// colour & stroke, undo / redo, then the actions: Scrolling capture, Edit, Pin, Done,
// Cancel.
Rectangle {
    id: root

    // Popovers open above the bar (it sits under the selection) or below it.
    property alias popDirection: tools.popDirection
    function closePopover() { tools.closePopover() }

    width: row.implicitWidth + 10
    height: row.implicitHeight + 10
    radius: Theme.radius
    color: Theme.panel
    border.color: Theme.line

    Row {
        id: row
        anchors.centerIn: parent
        spacing: 2

        AnnotationTools {
            id: tools
            target: Overlay
            anchors.verticalCenter: parent.verticalCenter
        }

        Item { width: 4; height: 1 }
        Rectangle {
            anchors.verticalCenter: parent.verticalCenter
            width: 1
            height: 22
            color: Theme.line2
        }
        Item { width: 4; height: 1 }

        IconButton {
            iconName: "scroll"
            tip: "Scrolling capture   Ctrl+L"
            onClicked: Overlay.scrollFromTool()
        }
        IconButton {
            iconName: "edit"
            tip: "Open in editor   Ctrl+E"
            onClicked: Overlay.openEditor()
        }
        IconButton {
            iconName: "pin"
            tip: "Pin to screen   Ctrl+P"
            onClicked: Overlay.pin()
        }
        // Done: what Enter does in Settings › Capture (copy, save or both), then Quick access.
        Btn {
            anchors.verticalCenter: parent.verticalCenter
            implicitHeight: 34
            primary: true
            iconName: "check"
            text: "Done"
            onClicked: Overlay.confirm()
            ToolTip.visible: hovered
            ToolTip.delay: 500
            ToolTip.text: "Done   Enter"
        }
        IconButton {
            id: close
            iconName: "x"
            iconColor: hovered ? Theme.danger : Theme.text
            tip: "Cancel   Esc"
            onClicked: Overlay.escape()
        }
    }
}
