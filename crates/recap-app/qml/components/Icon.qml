import QtQuick
import "qrc:/icons/icons.js" as Icons

// A stroke icon from assets/icons (ported from docs/01-design/ui.js), drawn in `color`.
// The SVG is rebuilt with the colour baked in, so no shader is needed.
Image {
    id: root
    property string name
    property color color: "white"
    property int size: 18
    property real strokeWidth: 2

    readonly property string markup: Icons.markup[name] || ""

    width: size
    height: size
    sourceSize: Qt.size(size, size)
    smooth: true
    cache: true
    source: markup === "" ? "" :
        "data:image/svg+xml;utf8," + encodeURIComponent(
            '<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none"'
            + ' stroke="' + color + '" stroke-opacity="' + color.a + '"'
            + ' stroke-width="' + strokeWidth + '" stroke-linecap="round" stroke-linejoin="round">'
            + markup + '</svg>')
}
