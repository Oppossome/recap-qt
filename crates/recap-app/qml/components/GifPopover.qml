import QtQuick
import QtQuick.Controls.Basic
import Recap

// Convert to GIF (`.gifpop` in shared.css; FEATURES › 05): frame rate, width, loop, a live
// estimate, Cancel / Convert. Shared by Quick access and History cards.
Rectangle {
    id: pop

    // The recording, as a `file://` URL.
    property string fileUrl
    property int fps: Gifs.defaultFps
    property string widthChoice: Gifs.defaultWidth
    property bool loopForever: Gifs.defaultLoop
    readonly property var choices: JSON.parse(AppSettings.choices)

    signal closeRequested()

    function reset() {
        fps = Gifs.defaultFps
        widthChoice = Gifs.defaultWidth
        loopForever = Gifs.defaultLoop
    }

    width: 250
    height: col.implicitHeight + 28
    radius: Theme.radius
    color: Theme.panelSolid
    border.color: Theme.line2

    // Keep clicks off the card below.
    MouseArea { anchors.fill: parent }

    Column {
        id: col
        x: 14; y: 14
        width: parent.width - 28
        spacing: 10

        Row {
            spacing: 8
            bottomPadding: 2
            Icon { name: "gif"; size: 16; color: Theme.gif; anchors.verticalCenter: parent.verticalCenter }
            Text { text: "Convert to GIF"; color: Theme.text; font.pixelSize: 13; font.weight: Font.DemiBold; anchors.verticalCenter: parent.verticalCenter }
        }
        Item {
            width: parent.width; height: 30
            Text { text: "Frame rate"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
            Seg {
                anchors.right: parent.right
                options: pop.choices["quick_access.gif.fps"]
                current: pop.fps
                onPicked: (v) => pop.fps = v
            }
        }
        Item {
            width: parent.width; height: 30
            Text { text: "Width"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
            Seg {
                anchors.right: parent.right
                options: pop.choices["quick_access.gif.width"]
                current: pop.widthChoice
                onPicked: (v) => pop.widthChoice = v
            }
        }
        Item {
            width: parent.width; height: 24
            Text { text: "Loop forever"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
            Toggle {
                anchors.right: parent.right
                anchors.verticalCenter: parent.verticalCenter
                checked: pop.loopForever
                onToggled: (c) => pop.loopForever = c
            }
        }
        Text {
            // Re-read when the probe lands.
            text: (Gifs.generation >= 0 ? Gifs.estimate(pop.fileUrl, pop.fps, pop.widthChoice) : "") || "Estimating…"
            color: Theme.muted
            font.family: Theme.mono
            font.pixelSize: 12
        }
        Row {
            anchors.right: parent.right
            spacing: 8
            Btn { text: "Cancel"; onClicked: pop.closeRequested() }
            Btn {
                text: "Convert"
                primary: true
                onClicked: {
                    Gifs.convert(pop.fileUrl, pop.fps, pop.widthChoice, pop.loopForever)
                    pop.closeRequested()
                }
            }
        }
    }
}
