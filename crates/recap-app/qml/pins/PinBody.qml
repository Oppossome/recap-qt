import QtQuick
import Recap

// A pinned image with its outline and shadow (`box-shadow: 0 0 0 1px accent, 0 18px 40px`),
// `pad` px in from the item's top-left corner. Drawn by the pin, and by the drag layer
// while the pin is dragged.
Item {
    id: body

    required property int pinId
    required property int pad
    property alias imageWidth: thumb.width
    property alias imageHeight: thumb.height

    width: thumb.width + 2 * pad
    height: thumb.height + 2 * pad

    Rectangle {
        x: body.pad - 1; y: body.pad - 1
        width: thumb.width + 2; height: thumb.height + 2
        radius: 5
        color: "transparent"
        border.color: Qt.rgba(124 / 255, 108 / 255, 1, 0.8)
    }
    Repeater {
        model: 3
        delegate: Rectangle {
            required property int index
            x: body.pad - 3 - index * 3
            y: body.pad + 2 - index
            width: thumb.width + 6 + index * 6
            height: thumb.height + 4 + index * 5
            radius: 6 + index * 3
            z: -1
            color: Qt.rgba(0, 0, 0, 0.16)
        }
    }
    CaptureThumb {
        id: thumb
        x: body.pad; y: body.pad
        radius: 4
        source: "pin:" + body.pinId
    }
}
