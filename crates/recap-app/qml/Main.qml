import QtQuick
import QtQml
import Recap

// Root object: one full-screen overlay window per screen (architecture §05). Overlay.start()
// freezes the screens; the windows show once the frames are in.
QtObject {
    id: root

    property Instantiator overlays: Instantiator {
        model: Qt.application.screens
        delegate: OverlayWindow {}
    }

    Component.onCompleted: Overlay.start()

    // Dev only: `recap --grab out.png [screenshot]` renders the first screen's overlay to a
    // PNG and quits. With `screenshot`, it first opens the capture tool and selects a region.
    readonly property int grabArg: Qt.application.arguments.indexOf("--grab")
    readonly property string grabMode: Qt.application.arguments[grabArg + 2] || "menu"

    property Connections grabber: Connections {
        target: Overlay
        enabled: root.grabArg > 0
        function onStateChanged() {
            if (Overlay.state === "menu" && root.grabMode === "screenshot") {
                Overlay.chooseMode("screenshot")
                const w = root.overlays.objectAt(0)
                Overlay.pointerPressed(0, w.width * 0.25, w.height * 0.3)
                Overlay.pointerMoved(0, w.width * 0.6, w.height * 0.62)
                Overlay.pointerReleased(0, w.width * 0.6, w.height * 0.62)
            }
            if (Overlay.state === "menu" || Overlay.state === "screenshot")
                root.grabTimer.start()
        }
    }

    property Timer grabTimer: Timer {
        interval: 600
        onTriggered: root.overlays.objectAt(0).page.grabToImage((r) => {
            r.saveToFile(Qt.application.arguments[root.grabArg + 1])
            Qt.quit()
        })
    }
}
