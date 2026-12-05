import QtQuick
import Recap

// Export progress and result (FEATURES › 06 › Export dialog): `Exporting MP4`, the range,
// a progress bar with `Frame x / N` and %, Cancel; then the file, its size and where it
// went, Show in folder, Copy file, Done.
Rectangle {
    id: dlg

    required property var session
    signal done()

    readonly property string state_: session.exportState
    visible: state_ !== "idle"
    color: Qt.rgba(0, 0, 0, 0.55)
    z: 20

    // Modal.
    MouseArea { anchors.fill: parent; hoverEnabled: true }

    Rectangle {
        anchors.centerIn: parent
        width: 400
        height: col.implicitHeight + 44
        radius: Theme.radius
        color: Theme.panelSolid
        border.color: Theme.line2

        Column {
            id: col
            x: 22; y: 22
            width: parent.width - 44
            spacing: 4

            Row {
                spacing: 8
                Icon {
                    anchors.verticalCenter: parent.verticalCenter
                    size: 18
                    name: dlg.state_ === "done" ? "check" : dlg.state_ === "failed" ? "warn" : "save"
                    color: dlg.state_ === "done" ? Theme.green : dlg.state_ === "failed" ? Theme.red : Theme.text
                }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    text: dlg.state_ === "done" ? "Export finished"
                        : dlg.state_ === "failed" ? "Export failed"
                        : "Exporting " + dlg.session.format.toUpperCase().replace("WEBM", "WebM")
                    color: Theme.text
                    font.pixelSize: 15
                    font.weight: Font.DemiBold
                }
            }

            Text {
                width: parent.width
                bottomPadding: 12
                wrapMode: Text.Wrap
                color: Theme.muted
                text: dlg.state_ === "done" ? dlg.session.exportFile + "\n" + dlg.session.exportInfo
                    : dlg.state_ === "failed" ? dlg.session.exportInfo
                    : dlg.session.time(dlg.session.start) + " → " + dlg.session.time(dlg.session.end)
                        + " · " + dlg.session.time(dlg.session.end - dlg.session.start)
                elide: Text.ElideMiddle
                maximumLineCount: 4
            }

            Column {
                visible: dlg.state_ === "running"
                width: parent.width
                spacing: 8
                Rectangle {
                    width: parent.width; height: 6; radius: 3
                    color: Qt.rgba(1, 1, 1, 0.1)
                    Rectangle {
                        width: parent.width * dlg.session.exportProgress
                        height: parent.height; radius: 3
                        color: Theme.accent
                        Behavior on width { NumberAnimation { duration: 100 } }
                    }
                }
                Item {
                    width: parent.width; height: 16
                    Text { text: dlg.session.exportFrames; color: Theme.muted; font.family: Theme.mono; font.pixelSize: 12 }
                    Text {
                        anchors.right: parent.right
                        text: Math.round(dlg.session.exportProgress * 100) + "%"
                        color: Theme.muted; font.family: Theme.mono; font.pixelSize: 12
                    }
                }
            }

            Item { width: 1; height: 16 }

            Row {
                anchors.right: parent.right
                spacing: 8
                Btn { visible: dlg.state_ === "running"; text: "Cancel"; onClicked: dlg.session.cancelExport() }
                Btn { visible: dlg.state_ === "failed"; text: "Close"; onClicked: dlg.session.dismissExport() }
                Btn { visible: dlg.state_ === "done"; iconName: "folder"; text: "Show in folder"; onClicked: dlg.session.showInFolder() }
                Btn { visible: dlg.state_ === "done"; iconName: "copy"; text: "Copy file"; onClicked: dlg.session.copyFile() }
                Btn { visible: dlg.state_ === "done"; text: "Done"; primary: true; onClicked: dlg.done() }
            }
        }
    }

    Timer {
        interval: 100
        repeat: true
        running: dlg.state_ === "running"
        onTriggered: dlg.session.pollExport()
    }
}
