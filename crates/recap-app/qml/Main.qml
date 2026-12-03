import QtQuick
import QtQuick.Controls.Basic
import Recap

// Milestone 1 host window. The Capture menu is shown in a normal window until the
// frozen-screen overlay exists (milestone 2).
ApplicationWindow {
    id: win
    width: 760
    height: 420
    visible: true
    title: "Recap"
    color: Theme.bg

    font.family: Theme.sans
    font.pixelSize: Theme.fontSize

    // Everything is inside `page` so the dev grab below can render it.
    Rectangle {
        id: page
        anchors.fill: parent
        color: Theme.bg

        CaptureMenu {
            id: menu
            anchors.centerIn: parent
            height: implicitHeight
            onStartMode: (mode) => toast.show(menu.modes[menu.selected].name + " is not built yet", "info", Theme.amber)
            onCancelled: toast.show("Cancelled — screens unfrozen", "x", Theme.muted)
            onHistoryRequested: toast.show("History is not built yet", "info", Theme.amber)
            onSettingsRequested: toast.show("Settings window is not built yet", "info", Theme.amber)
        }

        Text {
            anchors.left: parent.left
            anchors.bottom: parent.bottom
            anchors.margins: 12
            text: "Recap " + AppSettings.version
            color: Theme.dim
            font.pixelSize: 11
        }

        Toast { id: toast }
    }

    Connections {
        target: AppSettings
        function onRejected(message) { toast.show(message, "warn", Theme.red) }
    }

    // Dev only: `recap --grab out.png` renders the window to a PNG and quits.
    Timer {
        readonly property int argIndex: Qt.application.arguments.indexOf("--grab")
        running: argIndex > 0
        interval: 600
        onTriggered: page.grabToImage((r) => {
            r.saveToFile(Qt.application.arguments[argIndex + 1])
            Qt.quit()
        })
    }
}
