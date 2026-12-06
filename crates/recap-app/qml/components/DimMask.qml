import QtQuick

// Dims everything outside `hole` with four bands around it; without a hole, everything.
Item {
    id: mask

    property rect hole
    property color color
    readonly property bool none: hole.width <= 0 || hole.height <= 0

    Rectangle { color: mask.color; width: mask.width; height: mask.none ? mask.height : mask.hole.y }
    Rectangle { visible: !mask.none; color: mask.color; y: mask.hole.y + mask.hole.height; width: mask.width; height: mask.height - y }
    Rectangle { visible: !mask.none; color: mask.color; y: mask.hole.y; width: mask.hole.x; height: mask.hole.height }
    Rectangle { visible: !mask.none; color: mask.color; x: mask.hole.x + mask.hole.width; y: mask.hole.y; width: mask.width - x; height: mask.hole.height }
}
