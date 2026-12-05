import QtQuick
import QtQuick.Window
import Recap

// A pinned image (FEATURES › 02 › Pin to screen, `.pinned` in 02-capture-tool.html): the
// capture floats where it was taken, above normal windows; drag to move, × to close.
// A small layer surface without keyboard focus (architecture §05 › Windows).
//
// Dragging a layer surface: Wayland never tells a client where its surface is, and
// compositors disagree about which position drag events are relative to while the surface
// moves (Sway: where it was at the press; KWin: where it is now, which lags behind the
// moves we ask for). So the pin stays put while dragged: its own events then mean the same
// everywhere, the image is drawn in its screen's PinDragLayer, and the pin moves once, on
// release.
Window {
    id: win

    required property int pinId
    // This screen's drag layer (Main.qml keeps one per screen with pins).
    required property var dragLayer
    readonly property var info: JSON.parse(Windows.pinInfo(pinId) || "{}")
    // Room around the image for the shadow and the × that pokes out of the corner.
    readonly property int pad: 14
    readonly property Item page: page

    // Where the window is on its screen (logical px).
    property real posX: (info.x || 0) - pad
    property real posY: (info.y || 0) - pad
    property bool ready: false
    // A layer surface: moved with margins, dragged through the drag layer.
    property bool layered: false
    property bool dragging: false
    // Dropped: the drag layer lets go of the image once the pin has drawn itself there.
    property bool dropPending: false

    signal closed()

    objectName: "recap-pin-" + pinId
    title: "Recap Pinned image"
    flags: Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint | Qt.Tool
    color: "transparent"
    screen: Qt.application.screens[Math.min(info.screen || 0, Qt.application.screens.length - 1)]
    width: Math.max(1, Math.round(info.width || 1)) + 2 * pad
    height: Math.max(1, Math.round(info.height || 1)) + 2 * pad
    visible: ready

    Component.onCompleted: {
        layered = Windows.placePin(objectName, Math.round(posX), Math.round(posY))
        ready = true
        hint.shown = true
    }

    function unpin() {
        endDrag()
        releaseLayer()
        Windows.pinClosed(pinId)
        win.visible = false
        closed()
        Qt.callLater(win.destroy)
    }

    function releaseLayer() {
        dropPending = false
        if (dragLayer && dragLayer.pin === win) dragLayer.pin = null
    }

    // Drop: move the pin and draw it again; the drag layer empties after that frame.
    function endDrag() {
        if (!dragging) return
        dragging = false
        dropPending = true
        Windows.movePin(objectName, Math.round(posX), Math.round(posY))
        win.requestUpdate()
    }
    onFrameSwapped: if (dropPending) Qt.callLater(releaseLayer)

    Item {
        id: page
        anchors.fill: parent

        PinBody {
            id: body
            // Hidden while the drag layer shows the image. (Only the picture: the mouse
            // area keeps its grab.)
            visible: !(win.dragging && win.dragLayer && win.dragLayer.shownPin === win)
            pinId: win.pinId
            pad: win.pad
            imageWidth: win.width - 2 * win.pad
            imageHeight: win.height - 2 * win.pad
        }

        MouseArea {
            id: drag
            x: win.pad; y: win.pad
            width: body.imageWidth
            height: body.imageHeight
            hoverEnabled: true
            cursorShape: pressed ? Qt.ClosedHandCursor : Qt.OpenHandCursor
            // Press point: in the window (layer shell) or global (X11), and where the
            // window was then.
            property point grab
            property point from
            onPressed: (e) => {
                hint.shown = false
                from = Qt.point(win.posX, win.posY)
                if (win.layered && win.dragLayer && win.dragLayer.ready) {
                    grab = mapToItem(page, e.x, e.y)
                    win.dropPending = false
                    win.dragging = true
                    win.dragLayer.bodyX = win.posX
                    win.dragLayer.bodyY = win.posY
                    win.dragLayer.pin = win
                } else if (Qt.platform.pluginName.startsWith("wayland")) {
                    // A plain Wayland window: the compositor moves it.
                    win.startSystemMove()
                } else {
                    // X11: global coordinates are real.
                    grab = mapToGlobal(e.x, e.y)
                }
            }
            onPositionChanged: (e) => {
                if (!pressed) return
                if (win.dragging) {
                    // The pin has not moved, so its coordinates are a fixed frame.
                    const p = mapToItem(page, e.x, e.y)
                    win.posX = from.x + p.x - grab.x
                    win.posY = from.y + p.y - grab.y
                    win.dragLayer.bodyX = win.posX
                    win.dragLayer.bodyY = win.posY
                } else if (!Qt.platform.pluginName.startsWith("wayland")) {
                    const g = mapToGlobal(e.x, e.y)
                    win.posX = from.x + g.x - grab.x
                    win.posY = from.y + g.y - grab.y
                    Windows.movePin(win.objectName, Math.round(win.posX), Math.round(win.posY))
                }
            }
            onReleased: win.endDrag()
            onCanceled: win.endDrag()
        }

        // "Pinned — drag to move, × to close", briefly.
        Rectangle {
            id: hint
            property bool shown: false
            anchors.horizontalCenter: drag.horizontalCenter
            anchors.bottom: drag.bottom
            anchors.bottomMargin: 10
            width: hintRow.implicitWidth + 20
            height: 30
            radius: 8
            color: Theme.panel
            border.color: Theme.line2
            opacity: shown && drag.width > width + 20 ? 1 : 0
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
            x: win.pad + drag.width - width / 2 - 1
            y: win.pad - height / 2 + 1
            width: 22; height: 22; radius: 11
            color: closeMouse.containsMouse ? "#2a2d36" : "#111111"
            border.color: Theme.line2
            visible: (drag.containsMouse && !drag.pressed) || closeMouse.containsMouse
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
