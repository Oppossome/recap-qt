import QtQuick
import QtQuick.Controls.Basic
import Recap

// The floating toolbar under the selection (FEATURES › 02 › Toolbar): annotation tools,
// colour & stroke, undo / redo, then the actions. Pin comes with pinned windows.
Rectangle {
    id: root

    signal notBuilt(string what)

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
            iconName: "edit"
            tip: "Open in editor   Ctrl+E"
            onClicked: Overlay.openEditor()
        }
        IconButton {
            iconName: "pin"
            tip: "Pin to screen   Ctrl+P"
            onClicked: root.notBuilt("Pin to screen")
        }
        IconButton {
            iconName: "save"
            tip: "Save   Ctrl+S"
            onClicked: Overlay.save()
        }
        AbstractButton {
            id: copy
            anchors.verticalCenter: parent.verticalCenter
            implicitWidth: copyRow.implicitWidth + 24
            implicitHeight: 34
            hoverEnabled: true
            focusPolicy: Qt.NoFocus
            onClicked: Overlay.copy()
            background: Rectangle {
                radius: Theme.radiusSmall
                color: copy.hovered ? Qt.lighter(Theme.accent, 1.1) : Theme.accent
            }
            contentItem: Item {
                Row {
                    id: copyRow
                    anchors.centerIn: parent
                    spacing: 7
                    Icon { name: "copy"; size: 16; color: "white"; anchors.verticalCenter: parent.verticalCenter }
                    Text { text: "Copy"; color: "white"; font.weight: Font.Medium; anchors.verticalCenter: parent.verticalCenter }
                }
            }
            ToolTip.visible: hovered
            ToolTip.delay: 500
            ToolTip.text: "Copy   Enter / Ctrl+C"
        }
        IconButton {
            id: close
            iconName: "x"
            iconColor: hovered ? "#ff8592" : Theme.text
            tip: "Cancel   Esc"
            onClicked: Overlay.escape()
        }
    }
}
