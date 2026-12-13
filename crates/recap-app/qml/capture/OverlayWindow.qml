import QtQuick
import QtQuick.Controls.Basic
import Recap

// One screen of the capture overlay: the frozen frame, the dim, and the Capture menu (01)
// or the capture tool (02). Instantiated per screen by Main.qml.
ApplicationWindow {
    id: win

    required property var modelData
    required property int index

    readonly property bool recording: Overlay.state === "record"
    readonly property bool scrolling: Overlay.state === "scroll"
    // Scrolling capture after the area is chosen: over the live screen, keys after a click.
    readonly property bool scrollingLive: scrolling && ["capturing", "finishing"].indexOf(Overlay.scrollPhase) >= 0
    // Recording or scrolling capture, past choosing: input goes to the apps.
    readonly property bool passThrough: recordingLive || scrollingLive
    // Recording: shared screens while choosing an area, then only the one being recorded.
    readonly property bool shown: ["menu", "screenshot", "ocr", "colour"].indexOf(Overlay.state) >= 0
        || (recording && ["select", "countdown"].indexOf(Overlay.recPhase) >= 0 && Overlay.isShared(index))
        || (recording && ["live", "paused", "saving"].indexOf(Overlay.recPhase) >= 0
            && Overlay.activeScreen === index)
        || (scrolling && Overlay.scrollPhase === "select" && Overlay.isShared(index))
        || (scrollingLive && Overlay.activeScreen === index)
    readonly property bool recordingLive: recording && ["live", "paused", "saving"].indexOf(Overlay.recPhase) >= 0
    readonly property bool isFocusScreen: Overlay.focusScreen === index
    // The frozen frame: not while recording, which happens over the live screen, except
    // where nothing composites translucent windows (X11 without a compositing manager):
    // there the area is chosen and counted down on the frozen screen.
    readonly property bool frozenShown: (!recording && !scrolling) || (!Overlay.seeThrough && !passThrough)
    // Everything is inside `page` so a dev grab (dev/GrabScene.qml) can render it.
    readonly property Item page: page

    screen: modelData
    // Wayland ignores positions; other platforms need them for the right screen.
    x: modelData.virtualX
    y: modelData.virtualY
    width: modelData.width
    height: modelData.height
    flags: Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint
    objectName: "recap-overlay-" + index
    title: "Recap"
    // Transparent from the start: a window only gets an alpha channel if it has one when it
    // is created, and recording happens over the live screen. Black is painted behind the
    // frozen frame instead.
    color: "transparent"

    // A full-screen layer surface above everything, panels included (made in onCompleted,
    // which must happen before the first show). Without layer shell: a full-screen window.
    property bool ready: false
    property bool layered: false
    visibility: !ready || !shown ? Window.Hidden : layered ? Window.Windowed : Window.FullScreen

    Component.onCompleted: {
        layered = Overlay.prepareWindow(objectName)
        ready = true
    }

    font.family: Theme.sans
    font.pixelSize: Theme.fontSize

    // Keyboard input goes to the screen with the menu or the selection.
    function activate() {
        const focused = shown && isFocusScreen
        if (layered) {
            // While recording, typing goes to the apps; the control bar takes the keyboard
            // only once clicked.
            if (passThrough) Overlay.setKeyboardMode(objectName, focused ? 2 : 0)
            else Overlay.setKeyboard(objectName, focused)
        } else if (focused && !passThrough && Qt.platform.pluginName !== "offscreen") {
            raise()
            requestActivate()
        }
    }
    onShownChanged: activate()
    onIsFocusScreenChanged: activate()
    onPassThroughChanged: activate()

    Item {
        id: page
        anchors.fill: parent

        Rectangle {
            anchors.fill: parent
            color: "black"
            visible: win.frozenShown
        }
        FrozenScreen {
            anchors.fill: parent
            visible: win.frozenShown
            screenIndex: win.index
            generation: Overlay.generation
        }

        // Capture menu: every screen dimmed, the menu on the one with the pointer.
        Rectangle {
            anchors.fill: parent
            color: Theme.overlayDim(0.48)
            visible: Overlay.state === "menu"
        }

        CaptureMenu {
            anchors.centerIn: parent
            height: implicitHeight
            visible: Overlay.state === "menu" && Overlay.menuScreen === win.index
            onVisibleChanged: if (visible) forceActiveFocus()
            onStartMode: (mode) => Overlay.chooseMode(mode)
            onCancelled: Overlay.escape()
            // Leave the capture first (screens unfreeze), then show History.
            onHistoryRequested: { History.show(); Overlay.leave() }
            // Leave the capture first (screens unfreeze), then open Settings › Capture.
            onSettingsRequested: { Overlay.leave(); Windows.openSettings("capture") }
        }

        OcrMode {
            anchors.fill: parent
            screenIndex: win.index
            visible: Overlay.state === "ocr"
            enabled: visible
            onVisibleChanged: if (visible) forceActiveFocus()
        }

        RecordMode {
            anchors.fill: parent
            screenIndex: win.index
            windowName: win.objectName
            visible: win.recording
            enabled: visible
            onVisibleChanged: if (visible) forceActiveFocus()
        }

        ScrollMode {
            anchors.fill: parent
            screenIndex: win.index
            windowName: win.objectName
            visible: win.scrolling
            enabled: visible
            onVisibleChanged: if (visible) forceActiveFocus()
        }

        ColourPickMode {
            anchors.fill: parent
            screenIndex: win.index
            visible: Overlay.state === "colour"
            enabled: visible
            onVisibleChanged: if (visible) forceActiveFocus()
        }

        CaptureTool {
            anchors.fill: parent
            screenIndex: win.index
            visible: Overlay.state === "screenshot"
            enabled: visible
            onVisibleChanged: if (visible) forceActiveFocus()
        }

        // The menu follows the pointer between screens.
        HoverHandler {
            onHoveredChanged: if (hovered) Overlay.pointerEntered(win.index)
        }

        // Above the recent picks bar while Pick colour is open.
        Toast {
            id: toast
            y: parent.height - height - (Overlay.state === "colour" ? 92 : 28)
        }
    }

    Connections {
        target: Overlay
        function onToast(text, icon, tone) {
            if (win.isFocusScreen)
                toast.say(text, icon, tone)
        }
        // A problem found at start-up (a broken settings file) shows once, on the menu.
        function onStateChanged() {
            if (Overlay.state !== "menu" || Overlay.menuScreen !== win.index) return
            const warning = Daemon.takeStartupWarning()
            if (warning !== "") toast.say(warning, "warn", "info")
        }
    }

    Connections {
        target: AppSettings
        function onRejected(message) {
            if (win.isFocusScreen)
                toast.say(message, "warn", "error")
        }
    }
}
