import QtQuick
import QtQuick.Controls.Basic
import Recap

// The floating toolbar under the selection (FEATURES › 02 › Toolbar): annotation tools,
// colour & stroke, undo / redo, then the actions: Scrolling capture, Edit, Pin, Done,
// Cancel.
Rectangle {
    id: root

    // Popovers open above the bar (it sits under the selection) or below it.
    property alias popUp: tools.popUp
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
        AbstractButton {
            id: done
            anchors.verticalCenter: parent.verticalCenter
            implicitWidth: doneRow.implicitWidth + 24
            implicitHeight: 34
            hoverEnabled: true
            focusPolicy: Qt.NoFocus
            onClicked: Overlay.confirm()
            background: Rectangle {
                radius: Theme.radiusSmall
                color: done.hovered ? Qt.lighter(Theme.accent, 1.1) : Theme.accent
            }
            contentItem: Item {
                Row {
                    id: doneRow
                    anchors.centerIn: parent
                    spacing: 7
                    Icon { name: "check"; size: 16; color: "white"; anchors.verticalCenter: parent.verticalCenter }
                    Text { text: "Done"; color: "white"; font.weight: Font.Medium; anchors.verticalCenter: parent.verticalCenter }
                }
            }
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
