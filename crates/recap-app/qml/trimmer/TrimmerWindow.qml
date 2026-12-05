import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Shapes
import QtMultimedia
import Recap

// Video trimmer (06): a normal app window with a top bar, the preview, transport and
// timeline on the left and the trim / export panel on the right. Each window has its own
// TrimmerSession (the file, the range, the export); any number can be open and exporting
// at once. Created by Main.qml for a `Windows` open request.
ApplicationWindow {
    id: win

    required property int requestId
    // Everything is inside `page` so the dev grab (Main.qml) can render it.
    readonly property Item page: page
    readonly property TrimmerSession session: session

    // Playhead, seconds; follows the player while playing.
    property real cur: 0
    property bool loopOn: true
    property real speed: 1
    readonly property bool playing: player.playbackState === MediaPlayer.PlayingState

    width: 1280
    height: 820
    minimumWidth: 900
    minimumHeight: 600
    visible: true
    title: (session.name || "Recap Trim") + " — Recap Trim"
    color: Theme.bg
    font.family: Theme.sans
    font.pixelSize: Theme.fontSize

    TrimmerSession {
        id: session
        onLoadedChanged: if (loaded) win.seek(0)
        onToast: (text, icon, tone) => toast.show(text, icon, tone === "error" ? Theme.red : tone === "info" ? Theme.amber : Theme.green)
    }

    Component.onCompleted: {
        Windows.trimmerOpened()
        session.loadRequest(requestId)
        page.forceActiveFocus()
    }

    onClosing: {
        player.stop()
        Windows.trimmerClosed()
        Qt.callLater(win.destroy)
    }

    // ----- playback -------------------------------------------------------------------------

    MediaPlayer {
        id: player
        source: session.loaded ? session.source : ""
        videoOutput: video
        audioOutput: AudioOutput {}
        playbackRate: win.speed
        // Show the first frame once loaded (once: pausing reports LoadedMedia again).
        property bool primed: false
        onSourceChanged: primed = false
        onMediaStatusChanged: {
            if (mediaStatus !== MediaPlayer.LoadedMedia || primed) return
            primed = true
            Qt.callLater(() => { player.pause(); player.setPosition(win.cur * 1000) })
        }
        onPositionChanged: {
            if (!win.playing) return
            const t = position / 1000
            if (t >= session.end) {
                if (win.loopOn) {
                    setPosition(session.start * 1000)
                    win.cur = session.start
                } else {
                    pause()
                    win.cur = session.end
                    setPosition(session.end * 1000)
                }
            } else {
                win.cur = t
            }
        }
    }

    function seek(t) {
        cur = Math.max(0, Math.min(session.duration, t))
        player.setPosition(cur * 1000)
    }

    // Playing from outside the range jumps to its start.
    function setPlaying(p) {
        if (p) {
            const from = session.playFrom(cur)
            if (from !== cur) seek(from)
            player.play()
        } else {
            player.pause()
        }
    }

    function step(dt) {
        player.pause()
        seek(cur + dt)
    }

    // ----- layout -----------------------------------------------------------------------------

    Item {
        id: page
        anchors.fill: parent
        focus: true

        Keys.onPressed: (e) => {
            if (panel.typing || session.exportState !== "idle") return
            const ctrl = e.modifiers & Qt.ControlModifier
            const shift = e.modifiers & Qt.ShiftModifier
            if (e.key === Qt.Key_Space) win.setPlaying(!win.playing)
            else if (e.key === Qt.Key_I) session.startHere(win.cur)
            else if (e.key === Qt.Key_O) session.endHere(win.cur)
            else if (e.key === Qt.Key_L) win.loopOn = !win.loopOn
            else if (e.key === Qt.Key_Left) win.step(shift ? -1 : -1 / session.fps)
            else if (e.key === Qt.Key_Right) win.step(shift ? 1 : 1 / session.fps)
            else if (e.key === Qt.Key_Home) win.seek(session.start)
            else if (e.key === Qt.Key_End) { player.pause(); win.seek(session.end) }
            else if (ctrl && e.key === Qt.Key_W) win.close()
            else if (ctrl && e.key === Qt.Key_Comma) session.openSettings()
            else if (e.key === Qt.Key_Return || e.key === Qt.Key_Enter) session.startExport()
            else if (ctrl && (e.key === Qt.Key_S || e.key === Qt.Key_E)) session.startExport()
            else return
            e.accepted = true
        }

        // Top bar: brand, file, Cancel / Done.
        Rectangle {
            id: topbar
            width: parent.width
            height: 52
            z: 3
            color: Theme.panelSolid
            Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.line }

            Row {
                anchors.left: parent.left
                anchors.leftMargin: 14
                anchors.verticalCenter: parent.verticalCenter
                spacing: 10
                Item {
                    width: 22; height: 22
                    anchors.verticalCenter: parent.verticalCenter
                    Shape {
                        anchors.fill: parent
                        ShapePath {
                            strokeColor: "transparent"
                            fillGradient: ConicalGradient {
                                centerX: 11; centerY: 11; angle: 210
                                GradientStop { position: 0.0; color: "#7c6cff" }
                                GradientStop { position: 0.2; color: "#ff6b9a" }
                                GradientStop { position: 0.4; color: "#ffb02e" }
                                GradientStop { position: 0.6; color: "#3ddc97" }
                                GradientStop { position: 0.8; color: "#3fa7ff" }
                                GradientStop { position: 1.0; color: "#7c6cff" }
                            }
                            PathRectangle { x: 0; y: 0; width: 22; height: 22; radius: 7 }
                        }
                    }
                    Rectangle { anchors.centerIn: parent; width: 10; height: 10; radius: 5; color: Theme.panelSolid }
                }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    text: "Recap <font color='" + Theme.muted + "'>Trim</font>"
                    textFormat: Text.RichText
                    color: Theme.text
                    font.pixelSize: 14
                    font.weight: Font.Bold
                }
                Rectangle { width: 1; height: 22; color: Theme.line2; anchors.verticalCenter: parent.verticalCenter }
                // Name and details give way to the buttons on narrow windows.
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    text: session.name
                    color: Theme.text
                    font.weight: Font.DemiBold
                    elide: Text.ElideMiddle
                    width: Math.max(60, Math.min(implicitWidth, 420, topbar.width - topActions.width - 200))
                }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    visible: topbar.width - topActions.width > 760
                    text: session.meta
                    color: Theme.muted
                }
            }

            Row {
                id: topActions
                anchors.right: parent.right
                anchors.rightMargin: 14
                anchors.verticalCenter: parent.verticalCenter
                spacing: 8
                IconButton { iconName: "gear"; tip: "Settings   Ctrl+,"; onClicked: session.openSettings() }
                Btn { text: "Cancel"; onClicked: win.close() }
                // Done: export with the panel's settings into the recordings folder; the
                // window closes when it is finished and the file goes to Quick access.
                Btn {
                    iconName: "check"; text: "Done"; primary: true
                    enabled: session.loaded && session.exportState !== "running"
                    onClicked: session.startExport()
                }
            }
        }

        // Left: preview, transport, timeline.
        Item {
            id: work
            anchors.top: topbar.bottom
            anchors.left: parent.left
            anchors.right: panel.left
            anchors.bottom: parent.bottom

            Rectangle {
                id: preview
                anchors.top: parent.top
                anchors.bottom: transport.top
                width: parent.width
                color: "#0a0b0f"

                Rectangle {
                    id: pvBox
                    readonly property real ar: session.videoHeight > 0 ? session.videoWidth / session.videoHeight : 16 / 9
                    readonly property real availW: preview.width - 48
                    readonly property real availH: preview.height - 48
                    anchors.centerIn: parent
                    width: Math.max(1, Math.min(availW, availH * ar))
                    height: width / ar
                    radius: 8
                    color: "black"
                    border.color: Qt.rgba(1, 1, 1, 0.06)
                    visible: session.loaded

                    VideoOutput {
                        id: video
                        anchors.fill: parent
                        anchors.margins: 1
                        fillMode: VideoOutput.PreserveAspectFit
                    }

                    // Play button until playing.
                    Rectangle {
                        anchors.centerIn: parent
                        width: 64; height: 64; radius: 32
                        color: Qt.rgba(0, 0, 0, 0.55)
                        opacity: win.playing ? 0 : 1
                        Behavior on opacity { NumberAnimation { duration: 150 } }
                        Icon { anchors.centerIn: parent; anchors.horizontalCenterOffset: 3; name: "play"; size: 26; color: "white" }
                    }

                    // Time from the trim start.
                    Rectangle {
                        x: 10; y: 10
                        width: tag.implicitWidth + 14
                        height: 20
                        radius: 5
                        color: Qt.rgba(0, 0, 0, 0.6)
                        Text {
                            id: tag
                            anchors.centerIn: parent
                            text: session.time(Math.max(0, win.cur - session.start))
                            color: Theme.text
                            font.family: Theme.mono
                            font.pixelSize: 11
                            font.weight: Font.DemiBold
                        }
                    }

                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onClicked: { page.forceActiveFocus(); win.setPlaying(!win.playing) }
                    }
                }

                Text {
                    visible: !session.loaded
                    anchors.centerIn: parent
                    text: session.error !== "" ? session.error : "Opening…"
                    color: session.error !== "" ? Theme.red : Theme.muted
                }
            }

            // Transport.
            Rectangle {
                id: transport
                anchors.bottom: timeline.top
                width: parent.width
                height: 60
                color: Theme.panelSolid
                Rectangle { width: parent.width; height: 1; color: Theme.line }

                Row {
                    anchors.left: parent.left
                    anchors.leftMargin: 16
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 6
                    IconButton { iconName: "skipBack"; tip: "Go to trim start   Home"; anchors.verticalCenter: parent.verticalCenter; onClicked: win.seek(session.start) }
                    AbstractButton {
                        id: playBtn
                        anchors.verticalCenter: parent.verticalCenter
                        implicitWidth: 40; implicitHeight: 40
                        hoverEnabled: true
                        focusPolicy: Qt.NoFocus
                        onClicked: win.setPlaying(!win.playing)
                        background: Rectangle { radius: 20; color: playBtn.hovered ? "#e6e6e6" : "white" }
                        contentItem: Item {
                            Icon {
                                anchors.centerIn: parent
                                anchors.horizontalCenterOffset: win.playing ? 0 : 1
                                name: win.playing ? "pause" : "play"
                                size: 18
                                color: "#111111"
                            }
                        }
                        ToolTip.visible: hovered
                        ToolTip.delay: 500
                        ToolTip.text: "Play / pause   Space"
                    }
                    IconButton { iconName: "skipFwd"; tip: "Go to trim end   End"; anchors.verticalCenter: parent.verticalCenter; onClicked: { player.pause(); win.seek(session.end) } }
                    Text {
                        anchors.verticalCenter: parent.verticalCenter
                        leftPadding: 10
                        text: session.time(win.cur) + " <font color='" + Theme.dim + "'>/ " + session.time(session.duration) + "</font>"
                        textFormat: Text.RichText
                        color: Theme.text
                        font.family: Theme.mono
                        font.pixelSize: 14
                        font.weight: Font.DemiBold
                    }
                }

                Row {
                    anchors.right: parent.right
                    anchors.rightMargin: 16
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 8
                    IconButton {
                        anchors.verticalCenter: parent.verticalCenter
                        iconName: "repeat"
                        tip: "Loop trimmed range   L"
                        iconColor: win.loopOn ? Theme.accent2 : Theme.text
                        background: Rectangle {
                            radius: Theme.radiusSmall
                            color: win.loopOn ? Theme.accentSoft : parent.hovered ? Theme.hover : "transparent"
                        }
                        onClicked: win.loopOn = !win.loopOn
                    }
                    Seg {
                        anchors.verticalCenter: parent.verticalCenter
                        options: [{ v: 0.5, l: "0.5×" }, { v: 1, l: "1×" }, { v: 2, l: "2×" }]
                        current: win.speed
                        onPicked: (v) => win.speed = v
                    }
                }
            }

            Timeline {
                id: timeline
                anchors.bottom: parent.bottom
                width: parent.width
                height: implicitHeight
                session: session
                cur: win.cur
                onSeek: (t) => { player.pause(); page.forceActiveFocus(); win.seek(t) }
                onPlayRange: { win.seek(session.start); player.play() }
            }

            Toast { id: toast }
        }

        TrimPanel {
            id: panel
            anchors.right: parent.right
            anchors.top: topbar.bottom
            anchors.bottom: parent.bottom
            width: 300
            session: session
            cur: win.cur
            onDoneTyping: page.forceActiveFocus()
        }

        ExportDialog {
            anchors.fill: parent
            session: session
        }
    }

    // Exporting: stop playback. Finished: close; the export is already in Quick access.
    Connections {
        target: session
        function onExportStateChanged() {
            if (session.exportState === "running") player.pause()
            else if (session.exportState === "done") win.close()
        }
    }
}
