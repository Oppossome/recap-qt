import QtQuick
import QtQuick.Window
import Recap

// Where a pinned image is drawn while it is dragged (architecture §04 › recap-app): one per
// screen with pins, covering the screen in the pins' layer and coordinates, transparent and
// taking no input.
//
// It stays mapped while its screen has pins, and is empty except during a drag. Mapping it
// for each drag would play the compositor's open and close animations (KWin treats layer
// surfaces of unknown scope as normal windows), which showed as a fading second copy of
// the image.
Window {
    id: layer

    required property int screenIndex

    // The pin being dragged and where its window's top-left corner is (logical px).
    property var pin: null
    property real bodyX: 0
    property real bodyY: 0
    // The pin that is on screen here: it can hide its own copy.
    property var shownPin: null
    // A layer surface (false without layer shell: pins then move themselves).
    property bool ready: false

    objectName: "recap-pin-drag-" + screenIndex
    title: "Recap Pinned image"
    flags: Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint | Qt.Tool
        | Qt.WindowTransparentForInput
    color: "transparent"
    screen: Qt.application.screens[Math.min(screenIndex, Qt.application.screens.length - 1)]
    width: screen ? screen.width : 1
    height: screen ? screen.height : 1
    visible: ready

    Component.onCompleted: ready = Windows.placePinDrag(objectName)

    onPinChanged: if (!pin) shownPin = null
    onFrameSwapped: shownPin = pin

    PinBody {
        visible: layer.pin !== null
        x: layer.bodyX
        y: layer.bodyY
        pinId: layer.pin ? layer.pin.pinId : 0
        pad: layer.pin ? layer.pin.pad : 0
        imageWidth: layer.pin ? layer.pin.width - 2 * layer.pin.pad : 1
        imageHeight: layer.pin ? layer.pin.height - 2 * layer.pin.pad : 1
    }
}
