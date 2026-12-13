import QtQuick
import QtQuick.Controls.Basic
import Recap

// The toolbar while capturing (`.bar` in the mockup): status, Auto-scroll / Stop, Start
// over, Open in editor, Done and Cancel (FEATURES › 09 › Toolbar).
Rectangle {
    id: bar

    signal clickedBar()

    readonly property bool finishing: Overlay.scrollPhase === "finishing"
    readonly property bool gap: Overlay.scrollGap
    readonly property bool done: !gap && (Overlay.scrollEnded || Overlay.scrollLimited)
    readonly property bool live: !gap && !done && (Overlay.scrollAuto || Overlay.scrollMoved)

    width: row.implicitWidth + 10
    height: 44
    radius: Theme.radius
    color: Theme.panel
    border.color: Theme.line

    // Any click gives the bar the keyboard (Enter, Esc, Ctrl+C…).
    MouseArea {
        anchors.fill: parent
        onPressed: (m) => { bar.clickedBar(); m.accepted = false }
    }

    component Sep: Rectangle {
        anchors.verticalCenter: parent.verticalCenter
        width: 1; height: 22
        color: Theme.line2
    }

    Row {
        id: row
        anchors.verticalCenter: parent.verticalCenter
        x: 5
        spacing: 2

        // Status: a dot and one line.
        Row {
            anchors.verticalCenter: parent.verticalCenter
            leftPadding: 8
            rightPadding: 10
            spacing: 8
            width: Math.max(236, implicitWidth)
            Rectangle {
                id: dot
                anchors.verticalCenter: parent.verticalCenter
                width: 8; height: 8; radius: 4
                color: bar.gap ? Theme.red : bar.done ? Theme.green : Theme.accent2
                Rectangle {
                    anchors.centerIn: parent
                    width: 14; height: 14; radius: 7
                    color: "transparent"
                    border.width: 3
                    border.color: bar.gap ? Qt.rgba(1, 77 / 255, 94 / 255, 0.2)
                        : bar.done ? Qt.rgba(61 / 255, 220 / 255, 151 / 255, 0.18) : Theme.accentSoft
                }
                SequentialAnimation on opacity {
                    running: bar.live
                    loops: Animation.Infinite
                    NumberAnimation { to: 0.35; duration: 500; easing.type: Easing.InOutSine }
                    NumberAnimation { to: 1; duration: 500; easing.type: Easing.InOutSine }
                    onStopped: dot.opacity = 1
                }
            }
            Text {
                id: statusText
                objectName: "scrollStatus"
                anchors.verticalCenter: parent.verticalCenter
                textFormat: Text.StyledText
                color: bar.gap ? Theme.danger : Theme.muted
                font.pixelSize: 12
                readonly property string size: "<b><font color='" + Theme.text + "'>" + Theme.px(Overlay.scrollHeight) + " px</font></b>"
                text: bar.finishing ? "Putting the image together…"
                    : bar.gap ? "<b>Gap</b> — scrolled too fast. Scroll back up slowly to fill it"
                    : Overlay.scrollLimited ? "<b><font color='" + Theme.text + "'>Reached the limit</font></b> · " + Theme.px(Overlay.scrollHeight) + " px"
                    : Overlay.scrollEnded ? "<b><font color='" + Theme.text + "'>Reached the end</font></b> · " + Theme.px(Overlay.scrollHeight) + " px"
                    : Overlay.scrollAuto ? "Auto-scrolling… " + size
                    : Overlay.scrollMoved ? "Capturing · " + size + " — keep scrolling"
                    : "Scroll the page to capture more"
            }
        }

        Sep {}

        Btn {
            id: auto
            anchors.verticalCenter: parent.verticalCenter
            implicitHeight: 34
            enabled: !bar.finishing && Overlay.scrollCanAuto && !Overlay.scrollLimited
            iconName: Overlay.scrollAuto ? "stop" : "scroll"
            text: Overlay.scrollAuto ? "Stop" : "Auto-scroll"
            onClicked: Overlay.scrollToggleAuto()
            ToolTip.visible: hovered
            ToolTip.delay: 400
            ToolTip.text: Overlay.scrollCanAuto ? (Overlay.scrollAuto ? "Stop scrolling" : "Scroll to the end for me")
                : "This desktop does not let Recap scroll for you"
        }
        IconButton {
            anchors.verticalCenter: parent.verticalCenter
            enabled: !bar.finishing
            iconName: "restart"
            tip: "Start over from here"
            onClicked: Overlay.scrollRestart()
        }

        Sep {}

        IconButton {
            anchors.verticalCenter: parent.verticalCenter
            enabled: !bar.finishing
            iconName: "edit"
            tip: "Open in editor   Ctrl+E"
            onClicked: Overlay.openEditor()
        }
        Btn {
            anchors.verticalCenter: parent.verticalCenter
            implicitHeight: 34
            enabled: !bar.finishing
            primary: true
            iconName: "check"
            text: "Done"
            onClicked: Overlay.confirm()
            ToolTip.visible: hovered
            ToolTip.delay: 400
            ToolTip.text: "Done   Enter"
        }
        IconButton {
            anchors.verticalCenter: parent.verticalCenter
            enabled: !bar.finishing
            iconName: "x"
            iconColor: hovered ? Theme.danger : Theme.text
            tip: "Cancel   Esc"
            onClicked: Overlay.escape()
        }
    }
}
