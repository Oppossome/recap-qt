import QtQuick
import QtQml
import Recap

// Root object: one full-screen overlay window per screen (architecture §05), the Quick
// access stack, History, and the Editor, Trimmer, Settings and pinned windows.
// Overlay.start() freezes the screens; the windows show once the frames are in.
//
// In the daemon, commands from the CLI (D-Bus) and global shortcuts arrive as
// Daemon.command. Dev runs (`recap --grab …`) script themselves in dev/GrabScene.qml.
QtObject {
    id: root

    // One Settings window (FEATURES › 07 › Opening).
    property Component settingsWindow: Component { SettingsWindow {} }
    property var settings: null
    // Pinned images: any number.
    property Component pinnedWindow: Component { PinnedWindow {} }
    property var pins: []
    // One PinDragLayer per screen with pins, by screen index, with its pin count. It stays
    // mapped while that screen has pins, so drags never open or close a surface.
    property Component pinDragLayer: Component { PinDragLayer {} }
    property var pinLayers: ({})

    function pinLayerFor(screen) {
        let entry = root.pinLayers[screen]
        if (!entry) {
            entry = { layer: root.pinDragLayer.createObject(null, { screenIndex: screen }), count: 0 }
            root.pinLayers[screen] = entry
        }
        entry.count += 1
        return entry.layer
    }

    function pinLayerDone(screen) {
        const entry = root.pinLayers[screen]
        if (!entry || --entry.count > 0) return
        delete root.pinLayers[screen]
        entry.layer.visible = false
        entry.layer.destroy()
    }

    property Connections daemon: Connections {
        target: Daemon
        function onCommand(name, arg) { root.run(name, arg) }
    }

    function run(name, arg) {
        if (name === "capture") {
            // A shortcut while the overlay is up does nothing, except Scrolling capture
            // while capturing: that is Done.
            if (Overlay.state === "idle") Overlay.start(arg)
            else if (arg === "scroll" && Overlay.scrollPhase === "capturing") Overlay.confirm()
        } else if (name === "history") {
            if (Overlay.state === "idle") History.show()
        } else if (name === "edit") {
            Windows.openFile(arg)
        } else if (name === "trim") {
            Windows.openVideo(arg)
        } else if (name === "settings") {
            root.openSettings(arg)
        } else if (name === "stop") {
            // Same as Stop on the control bar; nothing when not recording.
            if (Overlay.state === "record") Overlay.recordStop()
        } else if (name === "quit") {
            Qt.quit()
        }
    }

    function openSettings(section) {
        if (!root.settings) root.settings = root.settingsWindow.createObject(null)
        root.settings.openAt(section || "")
    }

    property Instantiator overlays: Instantiator {
        model: Qt.application.screens
        delegate: OverlayWindow {}
    }

    property QuickAccessWindow quickAccess: QuickAccessWindow {}
    property HistorySheet history: HistorySheet {}

    // Image editor windows: any number, one per open request (architecture §05).
    property Component editorWindow: Component { EditorWindow {} }
    property var editors: []
    // Video trimmer windows: any number (architecture §05).
    property Component trimmerWindow: Component { TrimmerWindow {} }
    property var trimmers: []

    // GIF conversions from Quick access and History cards.
    property Timer gifPoll: Timer {
        interval: 100
        repeat: true
        running: Gifs.jobs > 0
        onTriggered: Gifs.poll()
    }
    property Connections windows: Connections {
        target: Windows
        function onOpenEditor(request) {
            root.editors = root.keep(root.editors, root.editorWindow.createObject(null, { requestId: request }))
        }
        function onOpenTrimmer(request) {
            root.trimmers = root.keep(root.trimmers, root.trimmerWindow.createObject(null, { requestId: request }))
        }
        // An Editor export went to Quick access.
        function onCapturesChanged() { QuickAccess.sync() }
        function onShowSettings(section) { root.openSettings(section) }
        function onOpenPinned(id) {
            const info = JSON.parse(Windows.pinInfo(id) || "{}")
            const screen = Math.min(info.screen || 0, Qt.application.screens.length - 1)
            const w = root.pinnedWindow.createObject(null, {
                pinId: id, dragLayer: root.pinLayerFor(screen)
            })
            w.closed.connect(() => root.pinLayerDone(screen))
            root.pins = root.keep(root.pins, w)
        }
    }

    // Captures reach Quick access through the controller; pick them up when the overlay
    // closes.
    property Connections toQuickAccess: Connections {
        target: Overlay
        function onStateChanged() { QuickAccess.sync() }
    }

    // Windows created without a parent belong to JavaScript: keep each referenced until it
    // destroys itself on close (then it reads as null and is dropped).
    function keep(list, w) {
        return list.filter(x => x).concat([w])
    }

    // Dev runs (`recap --grab OUT MODE …`) script a scene and render it (dev/GrabScene.qml).
    readonly property int grabArg: Qt.application.arguments.indexOf("--grab")
    property Component grabScene: Component { GrabScene {} }
    Component.onCompleted: if (grabArg >= 0) grabScene.createObject(root, { app: root })
}
