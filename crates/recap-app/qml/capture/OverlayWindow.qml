import QtQuick
import QtQuick.Controls.Basic
import Recap

// One screen of the capture overlay: the frozen frame, the dim, and the Capture menu (01)
// or the capture tool (02). Instantiated per screen by Main.qml.
ApplicationWindow {
    id: win

    required property var modelData
    required property int index

    readonly property bool shown: Overlay.state === "menu" || Overlay.state === "screenshot"
    readonly property bool isFocusScreen: Overlay.focusScreen === index
    // Everything is inside `page` so the dev grab (Main.qml) can render it.
    readonly property Item page: page

    screen: modelData
    // Wayland ignores positions; other platforms need them for the right screen.
    x: modelData.virtualX
    y: modelData.virtualY
    width: modelData.width
    height: modelData.height
    flags: Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint
    visibility: shown ? Window.FullScreen : Window.Hidden
    title: "Recap"
    color: "black"

    font.family: Theme.sans
    font.pixelSize: Theme.fontSize

    function activate() {
        if (shown && isFocusScreen) {
            raise()
            requestActivate()
        }
    }
    onShownChanged: activate()
    onIsFocusScreenChanged: activate()

    function notBuilt(what) {
        toast.show(what + " is not built yet", "info", Theme.amber)
    }

    Item {
        id: page
        anchors.fill: parent

        FrozenScreen {
            anchors.fill: parent
            screenIndex: win.index
            generation: Overlay.generation
        }

        // Capture menu: every screen dimmed, the menu on the one with the pointer.
        Rectangle {
            anchors.fill: parent
            color: Qt.rgba(6 / 255, 8 / 255, 14 / 255, 0.48)
            visible: Overlay.state === "menu"
        }

        CaptureMenu {
            anchors.centerIn: parent
            height: implicitHeight
            visible: Overlay.state === "menu" && Overlay.menuScreen === win.index
            onVisibleChanged: if (visible) forceActiveFocus()
            onStartMode: (mode) => Overlay.chooseMode(mode)
            onCancelled: Overlay.escape()
            onHistoryRequested: win.notBuilt("History")
            onSettingsRequested: win.notBuilt("The Settings window")
        }

        CaptureTool {
            anchors.fill: parent
            screenIndex: win.index
            visible: Overlay.state === "screenshot"
            enabled: visible
            onVisibleChanged: if (visible) forceActiveFocus()
            onNotBuilt: (what) => win.notBuilt(what)
        }

        // The menu follows the pointer between screens.
        HoverHandler {
            onHoveredChanged: if (hovered) Overlay.pointerEntered(win.index)
        }

        Toast { id: toast }
    }

    Connections {
        target: Overlay
        function onToast(text, icon, tone) {
            if (win.isFocusScreen)
                toast.show(text, icon, tone === "error" ? Theme.red : tone === "info" ? Theme.amber : Theme.green)
        }
    }

    Connections {
        target: AppSettings
        function onRejected(message) {
            if (win.isFocusScreen)
                toast.show(message, "warn", Theme.red)
        }
    }
}
