import QtQuick
import QtQuick.Controls.Basic
import Recap

// Annotation tools, colour & stroke, undo / redo: the toolbar `annotate.js` builds
// (FEATURES › Annotation engine). Shared by the capture tool (horizontal, under the
// selection) and the Image editor (vertical rail, with Crop).
//
// `target` holds the state and takes the actions: the `Overlay` singleton or an
// `EditorSession`. Both have `tool`, `colour`, `strokeSize`, `canUndo`, `canRedo` and
// `setTool()`, `setColour()`, `setStrokeSize()`, `undo()`, `redo()`.
Grid {
    id: root

    required property var target
    property bool vertical: false
    property bool withCrop: false
    // Where the style popover opens: "up", "down" or "right".
    property string popDirection: "up"
    // Kept for the capture tool: popovers open up (true) or down.
    property bool popUp: true
    onPopUpChanged: if (!vertical) popDirection = popUp ? "up" : "down"

    function closePopover() { pop.open = false }

    flow: vertical ? Grid.TopToBottom : Grid.LeftToRight
    rows: vertical ? -1 : 1
    columns: vertical ? 1 : -1
    spacing: 2
    horizontalItemAlignment: Grid.AlignHCenter
    verticalItemAlignment: Grid.AlignVCenter

    readonly property var allTools: [
        { id: "select", icon: "cursor", label: "Select / move", key: "V" },
        { id: "crop", icon: "crop", label: "Crop", key: "C" },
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
    readonly property var tools: withCrop ? allTools : allTools.filter((t) => t.id !== "crop")

    component Separator: Item {
        width: root.vertical ? 34 : 9
        height: root.vertical ? 11 : 22
        Rectangle {
            anchors.centerIn: parent
            width: root.vertical ? 22 : 1
            height: root.vertical ? 1 : 22
            color: Theme.line2
        }
    }

    Repeater {
        model: root.tools
        delegate: IconButton {
            required property var modelData
            iconName: modelData.icon
            tip: modelData.label + "   " + modelData.key
            active: root.target.tool === modelData.id
            onClicked: {
                root.closePopover()
                root.target.setTool(modelData.id)
            }
        }
    }

    Separator {}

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
                    color: root.target.colour
                }
            }
        }

        // In a Popup so it is drawn and hit-tested in the window's overlay layer. As a plain
        // child it sits outside the button's bounds, and Qt stops delivering clicks to it
        // once the button has later siblings (undo / redo): they fell through to the canvas.
        Popup {
            id: popup
            visible: pop.open
            closePolicy: Popup.NoAutoClose
            padding: 0
            background: null
            x: root.popDirection === "right" ? parent.width + 17 : (parent.width - width) / 2
            y: root.popDirection === "right" ? -8
                : root.popDirection === "up" ? -height - 17 : parent.height + 17

            contentItem: StylePopover {
                id: pop
                target: root.target
            }
        }
    }

    Separator {}

    IconButton {
        iconName: "undo"
        tip: "Undo   Ctrl+Z"
        enabled: root.target.canUndo
        onClicked: root.target.undo()
    }
    IconButton {
        iconName: "redo"
        tip: "Redo   Ctrl+Shift+Z"
        enabled: root.target.canRedo
        onClicked: root.target.redo()
    }
}
