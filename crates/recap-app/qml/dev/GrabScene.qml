import QtQuick
import QtQml
import Recap

// Dev only: `recap --grab OUT MODE [ARG]` scripts a scene in `app` (Main.qml), renders it to
// OUT and quits; CI's "QML loads" step runs most modes. MODE is one of:
// - menu (default), screenshot, annotate, quick, history, editor, pin, ocr ["x0 y0 x1 y1"],
//   colour, record, scroll: the overlay. `screenshot` selects a region, `annotate` also draws one
//   of each annotation, `quick` copies it and renders Quick access, `history` renders
//   History, `editor` and `pin` open it in an Editor or a pinned window. `scroll`
//   auto-scrolls the test backend's Browser page, renders, then saves the image;
//   `scroll-tool` does the same from a region chosen in the capture tool (Ctrl+L).
// - trim FILE, trim2 FILE, gif FILE: Trimmers and To GIF (see mediaGrab).
// - settings [SECTION], settings-search QUERY: the Settings window.
QtObject {
    id: scene

    required property var app

    Component.onCompleted: {
        if (["trim", "trim2", "gif"].indexOf(scene.grabMode) >= 0) scene.mediaGrab.start()
        else if (scene.grabMode === "settings" || scene.grabMode === "settings-search") scene.settingsGrab.start()
        else Overlay.start("")
    }

    // `settings [SECTION]`: open Settings at a section and render it. `settings-search
    // QUERY`: type a search first.
    property Timer settingsGrab: Timer {
        property int ticks: 0
        interval: 200
        repeat: true
        onTriggered: {
            ticks++
            const arg = Qt.application.arguments[scene.grabArg + 3] || ""
            if (ticks === 1) {
                scene.app.openSettings(scene.grabMode === "settings" ? arg : "")
                if (scene.grabMode === "settings-search") scene.app.settings.search(arg)
            } else if (ticks === 6) {
                stop()
                scene.grabTo(scene.app.settings.page, Qt.application.arguments[scene.grabArg + 1], Qt.quit)
            }
        }
    }

    readonly property int grabArg: scene.app.grabArg
    readonly property string grabMode: Qt.application.arguments[grabArg + 2] || "menu"

    function grabDrag(tool, x0, y0, x1, y1) {
        const w = scene.app.overlays.objectAt(0)
        Overlay.setTool(tool)
        Overlay.pointerPressed(0, w.width * x0, w.height * y0)
        Overlay.pointerMoved(0, w.width * (x0 + x1) / 2, w.height * (y0 + y1) / 2, false)
        Overlay.pointerMoved(0, w.width * x1, w.height * y1, false)
        Overlay.pointerReleased(0, w.width * x1, w.height * y1)
    }

    function grabSetup() {
        const w = scene.app.overlays.objectAt(0)
        if (scene.grabMode === "ocr") {
            // The region to read, as fractions of the screen (an argument after the mode).
            const f = (Qt.application.arguments[scene.grabArg + 3] || "0.1 0.1 0.9 0.5").split(" ").map(Number)
            Overlay.chooseMode("ocr")
            Overlay.pointerPressed(0, w.width * f[0], w.height * f[1])
            Overlay.pointerMoved(0, w.width * f[2], w.height * f[3], false)
            Overlay.pointerReleased(0, w.width * f[2], w.height * f[3])
            scene.grabTimer.interval = 4000
            scene.grabTimer.start()
            return
        }
        if (scene.grabMode === "record") {
            Overlay.chooseMode("record")
            scene.recordGrab.start()
            return
        }
        if (scene.grabMode === "scroll") {
            Overlay.chooseMode("scroll")
            scene.scrollGrab.start()
            return
        }
        if (scene.grabMode === "scroll-tool") {
            Overlay.chooseMode("screenshot")
            scene.grabDrag("arrow", 0.12, 0.2, 0.48, 0.68)
            Overlay.scrollFromTool()
            scene.scrollGrab.start()
            return
        }
        if (scene.grabMode === "colour") {
            // Aim only: a pick copies and closes the overlay, leaving nothing to render.
            Overlay.chooseMode("colour")
            Overlay.pickAim(0, w.width * 0.1, w.height * 0.32)
            scene.grabTimer.start()
            return
        }
        if (scene.grabMode !== "menu") {
            Overlay.chooseMode("screenshot")
            scene.grabDrag("arrow", 0.25, 0.3, 0.6, 0.62)
        }
        if (["annotate", "quick", "history", "editor", "pin"].indexOf(scene.grabMode) >= 0) {
            scene.grabDrag("arrow", 0.3, 0.35, 0.42, 0.45)
            Overlay.setColour("#3fa7ff")
            scene.grabDrag("rect", 0.44, 0.34, 0.56, 0.44)
            Overlay.setStrokeSize(8)
            scene.grabDrag("highlighter", 0.3, 0.5, 0.5, 0.5)
            scene.grabDrag("pixelate", 0.5, 0.48, 0.58, 0.58)
            Overlay.setColour("#ffd23f")
            scene.grabDrag("step", 0.28, 0.33, 0.28, 0.33)
            scene.grabDrag("step", 0.32, 0.56, 0.32, 0.56)
            scene.grabDrag("text", 0.36, 0.55, 0.36, 0.55)
            Overlay.setDraftText("Annotated")
            Overlay.commitText()
        }
        if (scene.grabMode === "quick" || scene.grabMode === "history")
            Overlay.copy()
        if (scene.grabMode === "editor")
            Overlay.openEditor()
        if (scene.grabMode === "pin")
            Overlay.pin()
        if (scene.grabMode === "history")
            History.show()
        scene.grabTimer.start()
    }

    property Connections grabber: Connections {
        target: Overlay
        // Deferred: chooseMode changes the state again from inside this handler.
        function onStateChanged() {
            if (Overlay.state === "menu" && !scene.grabTimer.running)
                Qt.callLater(scene.grabSetup)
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
            const w = scene.app.overlays.objectAt(0)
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
                scene.grabTo(w.page, Qt.application.arguments[scene.grabArg + 1], () => Overlay.recordStop())
            } else if (grabbed && Overlay.state === "idle") {
                stop()
                Qt.quit()
            }
        }
    }

    // `scroll`: choose the test backend's Browser page (left of the Terminal over it),
    // auto-scroll it to the end, render, then save and wait for the overlay to close.
    property Timer scrollGrab: Timer {
        property int ticks: 0
        property int capturedAt: 0
        property bool grabbed: false
        interval: 100
        repeat: true
        onTriggered: {
            ticks++
            const w = scene.app.overlays.objectAt(0)
            const phase = Overlay.scrollPhase
            if (phase === "select") {
                Overlay.pointerPressed(0, w.width * 0.12, w.height * 0.2)
                Overlay.pointerMoved(0, w.width * 0.3, w.height * 0.45, false)
                Overlay.pointerMoved(0, w.width * 0.48, w.height * 0.68, false)
                Overlay.pointerReleased(0, w.width * 0.48, w.height * 0.68)
            } else if (phase === "capturing" && capturedAt === 0) {
                capturedAt = ticks
            } else if (phase === "capturing" && ticks === capturedAt + 5) {
                Overlay.scrollToggleAuto()
            } else if (phase === "capturing" && !grabbed && (Overlay.scrollEnded || ticks > capturedAt + 300)) {
                grabbed = true
                console.log("scroll: " + Overlay.scrollWidth + " x " + Overlay.scrollHeight
                            + ", header " + Overlay.scrollHeader + ", gap " + Overlay.scrollGap)
                scene.grabTo(w.page, Qt.application.arguments[scene.grabArg + 1], () => Overlay.save())
            } else if (grabbed && Overlay.state === "idle") {
                stop()
                Qt.quit()
            } else if (ticks > 600) {
                console.log("scroll: gave up in phase " + phase)
                stop()
                Qt.quit()
            }
        }
    }

    // `trim FILE`: open a Trimmer, set a range, render it. `trim2 FILE`: open two Trimmers
    // and export from both at once (GIF and WebM). A Trimmer closes itself once its export is
    // done, so when both are gone render Quick access, where the two exports land.
    // `gif FILE`: open History and convert FILE to a GIF, render while converting
    // (`OUT-busy.png`) and once the GIF is in.
    property Timer mediaGrab: Timer {
        property int ticks: 0
        property int doneAt: -1
        property int allDoneAt: -1
        property bool started: false
        interval: 200
        repeat: true
        onTriggered: {
            ticks++
            const file = Qt.application.arguments[scene.grabArg + 3]
            const out = Qt.application.arguments[scene.grabArg + 1]
            if (scene.grabMode === "gif") {
                if (!started) {
                    started = true
                    History.show()
                    if (!Gifs.convert(file, 10, "480", true)) Qt.exit(1)
                } else if (Gifs.jobs > 0 && ticks === 3) {
                    scene.grabTo(scene.app.history.page, out.replace(/\.png$/, "-busy.png"))
                } else if (Gifs.jobs === 0 && doneAt < 0) {
                    doneAt = ticks
                } else if (doneAt > 0 && ticks > doneAt + 10) {
                    stop()
                    scene.grabTo(scene.app.history.page, out, Qt.quit)
                }
                return
            }
            const n = scene.grabMode === "trim2" ? 2 : 1
            if (!started) {
                started = true
                for (let i = 0; i < n; i++) if (!Windows.openVideo(file)) Qt.exit(1)
                return
            }
            const t = scene.app.trimmers
            if (t.length < n) return
            // Only before the exports start: a finished trim2 export closes (and destroys) its
            // window, leaving `session` undefined.
            if (doneAt < 0)
                for (let i = 0; i < n; i++)
                    if (!t[i].session.loaded || t[i].session.filmstrip === "") return
            if (scene.grabMode === "trim") {
                if (doneAt < 0) {
                    doneAt = ticks
                    const s = t[0].session
                    s.setStart(0.4)
                    s.setEnd(s.duration - 0.4)
                    t[0].seek(1.0)
                } else if (ticks > doneAt + 8) {
                    stop()
                    scene.grabTo(t[0].page, out, Qt.quit)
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
                return
            }
            const state = (w) => w.session ? w.session.exportState : "closed"
            const finished = (w) => ["done", "closed"].includes(state(w))
            if (state(t[0]) === "failed" || state(t[1]) === "failed") {
                console.log("trim2: export failed:", state(t[0]), state(t[1]))
                Qt.exit(1)
            } else if (finished(t[0]) && finished(t[1])) {
                if (allDoneAt < 0) {
                    allDoneAt = ticks
                } else if (ticks > allDoneAt + 5) {
                    // Quick access has had a moment to show both exports.
                    stop()
                    scene.grabTo(scene.app.quickAccess.page, out, () => scene.quitLater.start())
                }
            }
        }
    }
    // `--grab`: save ITEM's window to PATH, then run THEN. A hidden window refuses the grab and
    // never calls back: fail now, not at the CI timeout.
    function grabTo(item, path, then) {
        const ok = item.grabToImage((r) => {
            r.saveToFile(path)
            if (then) then()
        })
        if (!ok) {
            console.error("--grab " + scene.grabMode + ": nothing on screen to grab")
            Qt.exit(1)
        }
    }

    // Let the exports reach Quick access and History first.
    property Timer quitLater: Timer { interval: 3000; onTriggered: Qt.quit() }

    property Timer grabTimer: Timer {
        interval: 1200
        onTriggered: {
            const page = scene.grabMode === "quick" ? scene.app.quickAccess.page
                : scene.grabMode === "history" ? scene.app.history.page
                : scene.grabMode === "editor" ? scene.app.editors[scene.app.editors.length - 1].page
                : scene.grabMode === "pin" ? scene.app.pins[0].page
                : scene.app.overlays.objectAt(0).page
            scene.grabTo(page, Qt.application.arguments[scene.grabArg + 1], Qt.quit)
        }
    }
}
