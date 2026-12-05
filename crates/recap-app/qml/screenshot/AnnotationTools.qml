import QtQuick
import Recap

// Annotation tools, colour & stroke, undo / redo: the toolbar `annotate.js` builds
// (FEATURES › Annotation engine). State lives in the Overlay singleton.
Row {
    id: root

    // The style popover opens above the bar (true) or below it.
    property bool popUp: true

    function closePopover() { pop.open = false }

    spacing: 2

    readonly property var tools: [
        { id: "select", icon: "cursor", label: "Select / move", key: "V" },
        { id: "pen", icon: "pen", label: "Pen", key: "P" },
        { id: "line", icon: "line", label: "Line", key: "L" },
        { id: "arrow", icon: "arrow", label: "Arrow", key: "A" },
        { id: "rect", icon: "rect", label: "Rectangle", key: "R" },
        { id: "ellipse", icon: "ellipse", label: "Ellipse", key: "E" },
        { id: "highlighter", icon: "highlighter", label: "Highlighter", key: "H" },
        { id: "text", icon: "text", label: "Text", key: "T" },
        { id: "step", icon: "step", label: "Step counter", key: "N" },
        { id: "pixelate", icon: "pixelate", label: "Pixelate", key: "B" }
    ]

    component Separator: Rectangle {
        anchors.verticalCenter: parent.verticalCenter
        width: 1
        height: 22
        color: Theme.line2
    }

    Repeater {
        model: root.tools
        delegate: IconButton {
            required property var modelData
            iconName: modelData.icon
            tip: modelData.label + "   " + modelData.key
            active: Overlay.tool === modelData.id
            onClicked: {
                root.closePopover()
                Overlay.setTool(modelData.id)
            }
        }
    }

    Item { width: 4; height: 1 }
    Separator {}
    Item { width: 4; height: 1 }

    IconButton {
        id: styleButton
        tip: pop.open ? "" : "Colour & stroke"
        onClicked: pop.open = !pop.open

        // Swatch dot with a panel-coloured gap and a light ring.
        Rectangle {
            anchors.centerIn: parent
            width: 25; height: 25; radius: 12.5
            color: Qt.rgba(1, 1, 1, 0.55)
            Rectangle {
                anchors.centerIn: parent
                width: 22; height: 22; radius: 11
                color: Theme.panelSolid
                Rectangle {
                    anchors.centerIn: parent
                    width: 18; height: 18; radius: 9
                    color: Overlay.colour
                }
            }
        }

        StylePopover {
            id: pop
            anchors.horizontalCenter: parent.horizontalCenter
            y: root.popUp ? -height - 17 : parent.height + 17
        }
    }

    Item { width: 4; height: 1 }
    Separator {}
    Item { width: 4; height: 1 }

    IconButton {
        iconName: "undo"
        tip: "Undo   Ctrl+Z"
        enabled: Overlay.canUndo
        onClicked: Overlay.undo()
    }
    IconButton {
        iconName: "redo"
        tip: "Redo   Ctrl+Shift+Z"
        enabled: Overlay.canRedo
        onClicked: Overlay.redo()
    }
}
