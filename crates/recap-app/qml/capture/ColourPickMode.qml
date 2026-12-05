import QtQuick
import QtQuick.Controls.Basic
import Recap

// Pick colour (FEATURES › 01 › Pick colour), in place over one frozen screen: the cursor is
// hidden, a crosshair marks the aim and a loupe magnifies 15 × 15 pixels around it. Shift
// slows the aim to a quarter.
// A click copies the colour and adds it to the recent picks. Esc or Done goes back to the
// Capture menu.
Item {
    id: mode

    property int screenIndex: 0

    // Where the loupe aims, logical px on this screen.
    property point aim: Qt.point(-1000, -1000)
    property bool hovering: area.containsMouse
    // Fine aim: Shift was pressed at `anchorMouse` while aiming at `anchorAim`.
    property bool fine: false
    property point anchorMouse
    property point anchorAim

    Keys.onPressed: (e) => {
        if (e.key === Qt.Key_Escape) {
            Overlay.escape()
            e.accepted = true
        }
    }

    function aimAt(mx, my, shift) {
        if (shift) {
            if (!fine) {
                fine = true
                anchorMouse = Qt.point(mx, my)
                anchorAim = aim.x < 0 ? Qt.point(mx, my) : aim
            }
            aim = Qt.point(anchorAim.x + (mx - anchorMouse.x) / 4, anchorAim.y + (my - anchorMouse.y) / 4)
        } else {
            fine = false
            aim = Qt.point(mx, my)
        }
        Overlay.pickAim(screenIndex, aim.x, aim.y)
    }

    MouseArea {
        id: area
        anchors.fill: parent
        hoverEnabled: true
        acceptedButtons: Qt.LeftButton
        cursorShape: Qt.BlankCursor
        onPositionChanged: (m) => mode.aimAt(m.x, m.y, (m.modifiers & Qt.ShiftModifier) !== 0)
        onPressed: (m) => {
            mode.forceActiveFocus()
            Overlay.pick()
        }
    }

    // Where it picks: a crosshair at the aim in place of the hidden cursor (which would be
    // in the wrong place during fine aim). The centre is left open so the picked pixel
    // shows; white arms with a dark outline read on any background.
    Item {
        id: reticle
        visible: loupeBox.visible
        x: mode.aim.x
        y: mode.aim.y
        readonly property int gap: 4
        readonly property int arm: 9
        Repeater {
            // Up, down, left, right.
            model: [[0, -1], [0, 1], [-1, 0], [1, 0]]
            delegate: Item {
                required property var modelData
                readonly property bool vertical: modelData[0] === 0
                readonly property real len: reticle.arm
                // Centre of the arm, relative to the aim.
                readonly property real cx: modelData[0] * (reticle.gap + len / 2)
                readonly property real cy: modelData[1] * (reticle.gap + len / 2)
                Rectangle {
                    x: parent.cx - width / 2
                    y: parent.cy - height / 2
                    width: parent.vertical ? 3 : parent.len + 2
                    height: parent.vertical ? parent.len + 2 : 3
                    color: Qt.rgba(0, 0, 0, 0.7)
                }
                Rectangle {
                    x: parent.cx - width / 2
                    y: parent.cy - height / 2
                    width: parent.vertical ? 1 : parent.len
                    height: parent.vertical ? parent.len : 1
                    color: "white"
                }
            }
        }
    }

    // The loupe: below-right of the aim, flipped to stay on screen.
    Item {
        id: loupeBox
        visible: mode.hovering && mode.aim.x >= 0
        readonly property bool flipX: mode.aim.x + 22 + 160 > mode.width
        readonly property bool flipY: mode.aim.y + 22 + 200 > mode.height
        x: flipX ? mode.aim.x - 176 : mode.aim.x + 22
        y: flipY ? mode.aim.y - 214 : mode.aim.y + 22
        width: 160
        height: 200

        // White ring with a dark edge around the magnified pixels.
        Rectangle {
            x: -1; y: -1
            width: 162; height: 162; radius: 81
            color: Qt.rgba(0, 0, 0, 0.4)
            Rectangle {
                anchors.centerIn: parent
                width: 160; height: 160; radius: 80
                color: "white"
            }
        }
        Loupe {
            x: 3; y: 3
            width: 154; height: 154
            screenIndex: mode.screenIndex
            aimX: mode.aim.x
            aimY: mode.aim.y
            generation: Overlay.generation
        }
        Rectangle {
            anchors.horizontalCenter: parent.horizontalCenter
            y: 170
            width: lbl.implicitWidth + 16
            height: 28
            radius: 8
            color: Qt.rgba(10 / 255, 11 / 255, 15 / 255, 0.9)
            Row {
                id: lbl
                anchors.centerIn: parent
                spacing: 8
                Rectangle {
                    width: 18; height: 18; radius: 5
                    color: Overlay.pickColour || "transparent"
                    border.color: Qt.rgba(1, 1, 1, 0.25)
                }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    text: Overlay.pickLabel
                    color: Theme.text
                    font.family: Theme.mono
                    font.pixelSize: 12
                    font.weight: Font.DemiBold
                }
            }
        }
    }

    // Recent picks, format switch, Done.
    Rectangle {
        visible: Overlay.focusScreen === mode.screenIndex
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.bottom: parent.bottom
        anchors.bottomMargin: 26
        width: bar.implicitWidth + 24
        height: 50
        radius: Theme.radius
        color: Theme.panel
        border.color: Theme.line

        // Over the bar the pointer is a normal pointer, and clicks do not pick.
        MouseArea {
            anchors.fill: parent
            hoverEnabled: true
            cursorShape: Qt.ArrowCursor
        }

        Row {
            id: bar
            anchors.centerIn: parent
            spacing: 12

            Row {
                anchors.verticalCenter: parent.verticalCenter
                spacing: 6
                Text {
                    visible: Overlay.picks.length === 0
                    anchors.verticalCenter: parent.verticalCenter
                    leftPadding: 4
                    rightPadding: 4
                    text: "Click anywhere to pick a colour"
                    color: Theme.muted
                    font.pixelSize: 12
                }
                Repeater {
                    model: Overlay.picks
                    delegate: Item {
                        id: swatch
                        required property string modelData
                        required property int index
                        width: 30; height: 30
                        Rectangle {
                            visible: swatch.index === 0
                            anchors.centerIn: parent
                            width: 38; height: 38; radius: 12
                            color: Theme.accent2
                            Rectangle { anchors.centerIn: parent; width: 34; height: 34; radius: 10; color: Theme.panelSolid }
                        }
                        Rectangle {
                            anchors.fill: parent
                            radius: 8
                            color: swatch.modelData
                            border.color: Qt.rgba(1, 1, 1, 0.2)
                        }
                        MouseArea {
                            id: swatchArea
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: Overlay.copyPick(swatch.index)
                        }
                        ToolTip.visible: swatchArea.containsMouse
                        ToolTip.delay: 300
                        ToolTip.text: Overlay.pickLabels[swatch.index] || ""
                    }
                }
            }

            // HEX / RGB / HSL, shared with Settings.
            Rectangle {
                anchors.verticalCenter: parent.verticalCenter
                width: fmtRow.implicitWidth + 4
                height: 30
                radius: Theme.radiusSmall
                color: Qt.rgba(1, 1, 1, 0.06)
                Row {
                    id: fmtRow
                    x: 2; y: 2
                    spacing: 2
                    Repeater {
                        model: [{ v: "hex", l: "HEX" }, { v: "rgb", l: "RGB" }, { v: "hsl", l: "HSL" }]
                        delegate: AbstractButton {
                            id: fb
                            required property var modelData
                            readonly property bool on: AppSettings.colourFormat === modelData.v
                            implicitWidth: fbl.implicitWidth + 20
                            implicitHeight: 26
                            hoverEnabled: true
                            focusPolicy: Qt.NoFocus
                            onClicked: AppSettings.colourFormat = modelData.v
                            background: Rectangle { radius: 6; color: fb.on ? Theme.panel3 : "transparent" }
                            contentItem: Text {
                                id: fbl
                                text: fb.modelData.l
                                color: fb.on || fb.hovered ? Theme.text : Theme.muted
                                font.weight: Font.Medium
                                horizontalAlignment: Text.AlignHCenter
                                verticalAlignment: Text.AlignVCenter
                            }
                        }
                    }
                }
            }

            Btn {
                anchors.verticalCenter: parent.verticalCenter
                text: "Done"
                key: "Esc"
                onClicked: Overlay.escape()
            }
        }
    }

    // The format is shared with Settings: relabel when either changes it.
    Connections {
        target: AppSettings
        function onColourFormatChanged() { Overlay.refreshPicks() }
    }

    HintBar {
        visible: Overlay.focusScreen === mode.screenIndex
        HintBar.Hint { icon: "pipette"; text: "Pick colour"; strong: true }
        HintBar.Hint { text: "Click to copy" }
        HintBar.Hint { key: "Shift"; text: "fine aim" }
        HintBar.Hint { key: "Esc"; text: "done" }
    }
}
