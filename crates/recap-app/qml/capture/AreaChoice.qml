import QtQuick
import QtQuick.Shapes
import Recap

// Choosing an area on the live screens (recording, scrolling capture): crosshair guides, the
// window under the pointer, the dragged area and their sizes. `mode` is the screen's
// RecordMode or ScrollMode.
Item {
    id: area
    required property Item mode
    property color guide
    // Before the hovered window's title and size.
    property string hoverPrefix
    // The area's size stays up after it is chosen (the recording countdown).
    property bool sizeShown: mode.choosing && mode.mine

    anchors.fill: parent

    Item {
        anchors.fill: parent
        visible: area.mode.choosing && Overlay.crosshairGuides && area.mode.pointerHere && !area.mode.mine
        Rectangle { x: 0; y: Math.round(Overlay.pointer.y); width: parent.width; height: 1; color: area.guide }
        Rectangle { x: Math.round(Overlay.pointer.x); y: 0; width: 1; height: parent.height; color: area.guide }
    }
    Shape {
        visible: area.mode.hovering
        anchors.fill: parent
        ShapePath {
            strokeColor: area.mode.tint
            strokeWidth: 2
            fillColor: "transparent"
            strokeStyle: ShapePath.DashLine
            dashPattern: [3, 2.5]
            PathRectangle { x: Overlay.hoverRect.x; y: Overlay.hoverRect.y; width: Overlay.hoverRect.width; height: Overlay.hoverRect.height }
        }
    }
    SizeLabel {
        visible: area.mode.hovering
        region: Overlay.hoverRect
        text: area.hoverPrefix + Overlay.hoverLabel
    }
    Rectangle {
        visible: area.mode.choosing && area.mode.mine
        x: area.mode.sel.x - 1; y: area.mode.sel.y - 1
        width: area.mode.sel.width + 2; height: area.mode.sel.height + 2
        color: "transparent"
        border.color: area.mode.tint
        border.width: 2
    }
    SizeLabel {
        visible: area.sizeShown
        region: area.mode.sel
        text: Overlay.sizeLabel
    }
}
