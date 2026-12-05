import QtQuick
import QtQuick.Window
import Recap

// A pinned image (FEATURES › 02 › Pin to screen, `.pinned` in 02-capture-tool.html): the
// capture floats where it was taken, above normal windows; drag to move, × to close.
// A small layer surface without keyboard focus (architecture §05 › Windows).
Window {
    id: win

    required property int pinId
    readonly property var info: JSON.parse(Windows.pinInfo(pinId) || "{}")
    // Room around the image for the shadow and the × that pokes out of the corner.
    readonly property int pad: 14
    readonly property Item page: page

    // Where the window is on its screen (logical px); dragging moves it.
    property real posX: (info.x || 0) - pad
    property real posY: (info.y || 0) - pad
    property bool ready: false

    objectName: "recap-pin-" + pinId
    title: "Recap Pinned image"
    flags: Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint | Qt.Tool
    color: "transparent"
    screen: Qt.application.screens[Math.min(info.screen || 0, Qt.application.screens.length - 1)]
    width: Math.max(1, Math.round(info.width || 1)) + 2 * pad
    height: Math.max(1, Math.round(info.height || 1)) + 2 * pad
    visible: ready

    Component.onCompleted: {
        Windows.placePin(objectName, Math.round(posX), Math.round(posY))
        ready = true
        hint.shown = true
    }

    function unpin() {
        Windows.pinClosed(pinId)
        win.visible = false
        Qt.callLater(win.destroy)
    }

    Item {
        id: page
        anchors.fill: parent

        // Outline and shadow (`box-shadow: 0 0 0 1px accent, 0 18px 40px`), kept inside the pad.
        Rectangle {
            x: win.pad - 1; y: win.pad - 1
            width: image.width + 2; height: image.height + 2
            radius: 5
            color: "transparent"
            border.color: Qt.rgba(124 / 255, 108 / 255, 1, 0.8)
        }
        Repeater {
            model: 3
            delegate: Rectangle {
                required property int index
                x: win.pad - 3 - index * 3
                y: win.pad + 2 - index
                width: image.width + 6 + index * 6
                height: image.height + 4 + index * 5
                radius: 6 + index * 3
                z: -1
                color: Qt.rgba(0, 0, 0, 0.16)
            }
        }

        CaptureThumb {
            id: image
            x: win.pad; y: win.pad
            width: win.width - 2 * win.pad
            height: win.height - 2 * win.pad
            radius: 4
            source: "pin:" + win.pinId
        }

        MouseArea {
            id: drag
            anchors.fill: image
            hoverEnabled: true
            cursorShape: pressed ? Qt.ClosedHandCursor : Qt.OpenHandCursor
            property point grab
            onPressed: (e) => {
                hint.shown = false
                grab = mapToGlobal(e.x, e.y)
                grab = Qt.point(grab.x - win.posX, grab.y - win.posY)
            }
            onPositionChanged: (e) => {
                if (!pressed) return
                const g = mapToGlobal(e.x, e.y)
                win.posX = g.x - grab.x
                win.posY = g.y - grab.y
                Windows.movePin(win.objectName, Math.round(win.posX), Math.round(win.posY))
            }
        }

        // "Pinned — drag to move, × to close", briefly.
        Rectangle {
            id: hint
            property bool shown: false
            anchors.horizontalCenter: image.horizontalCenter
            anchors.bottom: image.bottom
            anchors.bottomMargin: 10
            width: hintRow.implicitWidth + 20
            height: 30
            radius: 8
            color: Theme.panel
            border.color: Theme.line2
            opacity: shown && image.width > width + 20 ? 1 : 0
            visible: opacity > 0
            Behavior on opacity { NumberAnimation { duration: 160 } }
            Timer { running: hint.shown; interval: Theme.toastMs; onTriggered: hint.shown = false }
            Row {
                id: hintRow
                anchors.centerIn: parent
                spacing: 7
                Icon { name: "pin"; size: 14; color: Theme.green; anchors.verticalCenter: parent.verticalCenter }
                Text {
                    text: "Pinned — drag to move, × to close"
                    color: Theme.text
                    font.pixelSize: Theme.fontSmall
                    anchors.verticalCenter: parent.verticalCenter
                }
            }
        }

        // × on hover, poking out of the top-right corner.
        Rectangle {
            id: close
            x: win.pad + image.width - width / 2 - 1
            y: win.pad - height / 2 + 1
            width: 22; height: 22; radius: 11
            color: closeMouse.containsMouse ? "#2a2d36" : "#111111"
            border.color: Theme.line2
            visible: drag.containsMouse || closeMouse.containsMouse
            Icon { anchors.centerIn: parent; name: "x"; size: 12; color: "white" }
            MouseArea {
                id: closeMouse
                anchors.fill: parent
                anchors.margins: -3
                hoverEnabled: true
                cursorShape: Qt.PointingHandCursor
                onClicked: win.unpin()
            }
        }
    }
}
