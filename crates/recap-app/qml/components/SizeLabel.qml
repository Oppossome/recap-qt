import QtQuick
import Recap

// Dark `W × H` tag above a region (or inside it near the top edge when there is no room).
Rectangle {
    id: root
    property alias text: label.text
    // The region the tag belongs to.
    property rect region

    x: region.x
    y: region.y > 30 ? region.y - 27 : region.y + 6
    width: label.implicitWidth + 14
    height: 21
    radius: 5
    color: Qt.rgba(10 / 255, 11 / 255, 15 / 255, 0.88)

    Text {
        id: label
        anchors.centerIn: parent
        color: "white"
        font.pixelSize: 11
        font.weight: Font.DemiBold
    }
}
