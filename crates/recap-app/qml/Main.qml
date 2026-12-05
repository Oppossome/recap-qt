import QtQuick
import QtQml
import Recap

// Root object: one full-screen overlay window per screen (architecture §05) and the Quick
// access stack. Overlay.start() freezes the screens; the windows show once the frames are in.
QtObject {
    id: root

    property Instantiator overlays: Instantiator {
        model: Qt.application.screens
        delegate: OverlayWindow {}
    }

    property QuickAccessWindow quickAccess: QuickAccessWindow {}
    property HistorySheet history: HistorySheet {}

    // Image editor windows: any number, one per open request (architecture §05).
    property Component editorWindow: Component { EditorWindow {} }
    property var lastEditor: null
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
            root.lastEditor = root.editorWindow.createObject(null, { requestId: request })
        }
        function onOpenTrimmer(request) {
            root.trimmers.push(root.trimmerWindow.createObject(null, { requestId: request }))
        }
        // An Editor export went to Quick access.
        function onCapturesChanged() { QuickAccess.sync() }
    }

    // Captures reach Quick access through the controller; pick them up when the overlay
    // closes.
    property Connections toQuickAccess: Connections {
        target: Overlay
        function onStateChanged() { QuickAccess.sync() }
    }

    // `recap history` opens History; anything else freezes the screens for a capture.
    Component.onCompleted: {
        const command = Qt.application.arguments[1]
        if (command === "history") History.show()
        else if (command === "edit") { if (!Windows.openFile(Qt.application.arguments[2])) Qt.exit(1) }
        else if (command === "trim") { if (!Windows.openVideo(Qt.application.arguments[2])) Qt.exit(1) }
        else if (["trim", "trim2", "gif"].indexOf(root.grabMode) >= 0 && root.grabArg > 0) root.mediaGrab.start()
        else Overlay.start()
    }

    // Dev only: `recap --grab out.png MODE` renders a screen and quits. MODE is one of
    // screenshot, annotate, quick, history, editor, ocr ["x0 y0 x1 y1"], colour or record.
    // `screenshot` first opens the capture tool and
    // selects a region; `annotate` also draws one of each kind of annotation on it; `quick`
    // then copies it and renders the Quick access stack instead; `history` then opens and
    // renders History; `editor` opens the annotated region in an Editor and renders that.
    readonly property int grabArg: Qt.application.arguments.indexOf("--grab")
    readonly property string grabMode: Qt.application.arguments[grabArg + 2] || "menu"

    function grabDrag(tool, x0, y0, x1, y1) {
        const w = root.overlays.objectAt(0)
        Overlay.setTool(tool)
        Overlay.pointerPressed(0, w.width * x0, w.height * y0)
        Overlay.pointerMoved(0, w.width * (x0 + x1) / 2, w.height * (y0 + y1) / 2, false)
        Overlay.pointerMoved(0, w.width * x1, w.height * y1, false)
        Overlay.pointerReleased(0, w.width * x1, w.height * y1)
    }

    function grabSetup() {
        const w = root.overlays.objectAt(0)
        if (root.grabMode === "ocr") {
            // The region to read, as fractions of the screen (an argument after the mode).
            const f = (Qt.application.arguments[root.grabArg + 3] || "0.1 0.1 0.9 0.5").split(" ").map(Number)
            Overlay.chooseMode("ocr")
            Overlay.pointerPressed(0, w.width * f[0], w.height * f[1])
            Overlay.pointerMoved(0, w.width * f[2], w.height * f[3], false)
            Overlay.pointerReleased(0, w.width * f[2], w.height * f[3])
            root.grabTimer.interval = 4000
            root.grabTimer.start()
            return
        }
        if (root.grabMode === "record") {
            Overlay.chooseMode("record")
            root.recordGrab.start()
            return
        }
        if (root.grabMode === "colour") {
            Overlay.chooseMode("colour")
            for (const p of [[0.82, 0.55], [0.1, 0.32]]) {
                Overlay.pickAim(0, w.width * p[0], w.height * p[1])
                Overlay.pick()
            }
            root.grabTimer.start()
            return
        }
        if (root.grabMode !== "menu") {
            Overlay.chooseMode("screenshot")
            root.grabDrag("arrow", 0.25, 0.3, 0.6, 0.62)
        }
        if (["annotate", "quick", "history", "editor"].indexOf(root.grabMode) >= 0) {
            root.grabDrag("arrow", 0.3, 0.35, 0.42, 0.45)
            Overlay.setColour("#3fa7ff")
            root.grabDrag("rect", 0.44, 0.34, 0.56, 0.44)
            Overlay.setStrokeSize(8)
            root.grabDrag("highlighter", 0.3, 0.5, 0.5, 0.5)
            root.grabDrag("pixelate", 0.5, 0.48, 0.58, 0.58)
            Overlay.setColour("#ffd23f")
            root.grabDrag("step", 0.28, 0.33, 0.28, 0.33)
            root.grabDrag("step", 0.32, 0.56, 0.32, 0.56)
            root.grabDrag("text", 0.36, 0.55, 0.36, 0.55)
            Overlay.setDraftText("Annotated")
            Overlay.commitText()
        }
        if (root.grabMode === "quick" || root.grabMode === "history")
            Overlay.copy()
        if (root.grabMode === "editor")
            Overlay.openEditor()
        if (root.grabMode === "history")
            History.show()
        root.grabTimer.start()
    }

    property Connections grabber: Connections {
        target: Overlay
        enabled: root.grabArg > 0
        // Deferred: chooseMode changes the state again from inside this handler.
        function onStateChanged() {
            if (Overlay.state === "menu" && !root.grabTimer.running)
                Qt.callLater(root.grabSetup)
        }
    }

    // `record`: step through a whole recording, render it while live, then stop and wait for
    // the file before quitting.
    property Timer recordGrab: Timer {
        property int ticks: 0
        property bool grabbed: false
        interval: 100
        repeat: true
        onTriggered: {
            ticks++
            const w = root.overlays.objectAt(0)
            const phase = Overlay.recPhase
            if (phase === "select") {
                Overlay.pointerPressed(0, w.width * 0.2, w.height * 0.2)
                Overlay.pointerMoved(0, w.width * 0.6, w.height * 0.55, false)
                Overlay.pointerReleased(0, w.width * 0.6, w.height * 0.55)
            } else if (phase === "countdown") {
                Overlay.recordBegin()
            } else if (phase === "live" && !grabbed && ticks > 25) {
                grabbed = true
                Overlay.recordTick()
                w.page.grabToImage((r) => {
                    r.saveToFile(Qt.application.arguments[root.grabArg + 1])
                    Overlay.recordStop()
                })
            } else if (grabbed && Overlay.state === "idle") {
                stop()
                Qt.quit()
            }
        }
    }

    // `trim FILE`: open a Trimmer, set a range, render it. `trim2 FILE`: open two Trimmers
    // and export from both at once (GIF and WebM), render the second when both are done.
    // `gif FILE`: open History and convert FILE to a GIF, render while converting
    // (`OUT-busy.png`) and once the GIF is in.
    property Timer mediaGrab: Timer {
        property int ticks: 0
        property int doneAt: -1
        property bool started: false
        interval: 200
        repeat: true
        onTriggered: {
            ticks++
            const file = Qt.application.arguments[root.grabArg + 3]
            const out = Qt.application.arguments[root.grabArg + 1]
            const save = (item, path, then) => item.grabToImage((r) => { r.saveToFile(path); if (then) then() })
            if (root.grabMode === "gif") {
                if (!started) {
                    started = true
                    History.show()
                    if (!Gifs.convert(file, 10, "480", true)) Qt.exit(1)
                } else if (Gifs.jobs > 0 && ticks === 3) {
                    save(root.history.page, out.replace(/\.png$/, "-busy.png"))
                } else if (Gifs.jobs === 0 && doneAt < 0) {
                    doneAt = ticks
                } else if (doneAt > 0 && ticks > doneAt + 10) {
                    stop()
                    save(root.history.page, out, Qt.quit)
                }
                return
            }
            const n = root.grabMode === "trim2" ? 2 : 1
            if (!started) {
                started = true
                for (let i = 0; i < n; i++) if (!Windows.openVideo(file)) Qt.exit(1)
                return
            }
            const t = root.trimmers
            if (t.length < n) return
            for (let i = 0; i < n; i++)
                if (!t[i].session.loaded || t[i].session.filmstrip === "") return
            if (root.grabMode === "trim") {
                if (doneAt < 0) {
                    doneAt = ticks
                    const s = t[0].session
                    s.setStart(0.4)
                    s.setEnd(s.duration - 0.4)
                    t[0].seek(1.0)
                } else if (ticks > doneAt + 8) {
                    stop()
                    save(t[0].page, out, Qt.quit)
                }
                return
            }
            if (doneAt < 0) {
                doneAt = ticks
                t[0].session.format = "gif"
                t[1].session.format = "webm"
                for (let i = 0; i < n; i++) {
                    t[i].session.setStart(0.3)
                    t[i].session.setEnd(t[i].session.duration - 0.3)
                    t[i].session.startExport()
                }
                console.log("trim2: both exports started:", t[0].session.exportState, t[1].session.exportState)
            } else if (t[0].session.exportState === "done" && t[1].session.exportState === "done") {
                stop()
                save(t[1].page, out, () => root.quitLater.start())
            } else if (t[0].session.exportState === "failed" || t[1].session.exportState === "failed") {
                console.log("trim2: export failed:", t[0].session.exportInfo, t[1].session.exportInfo)
                Qt.exit(1)
            }
        }
    }
    // Let the exports reach Quick access and History first.
    property Timer quitLater: Timer { interval: 3000; onTriggered: Qt.quit() }

    property Timer grabTimer: Timer {
        interval: 1200
        onTriggered: {
            const page = root.grabMode === "quick" ? root.quickAccess.page
                : root.grabMode === "history" ? root.history.page
                : root.grabMode === "editor" ? root.lastEditor.page
                : root.overlays.objectAt(0).page
            page.grabToImage((r) => {
                r.saveToFile(Qt.application.arguments[root.grabArg + 1])
                Qt.quit()
            })
        }
    }
}
