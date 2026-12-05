import QtQuick
import QtQuick.Shapes
import Recap

// The Trimmer's timeline (`.timeline` in 06): time ruler, filmstrip, System and Mic
// waveforms, the trim range with its handles, and the playhead (FEATURES › 06 › Timeline).
// Drag a handle to set start / end, drag inside the range to move it, click or drag
// elsewhere to seek, double-click the range to play it.
Rectangle {
    id: tl

    required property var session
    // Playhead, seconds.
    property real cur: 0

    signal seek(real t)
    signal playRange()

    readonly property real duration: Math.max(0.001, session.duration)

    implicitHeight: 10 + lanesCol.implicitHeight + 16
    color: Theme.panelSolid
    Rectangle { width: parent.width; height: 1; color: Theme.line }

    function tToX(t) { return t / tl.duration * lanes.width }
    function xToT(x) { return Math.max(0, Math.min(tl.duration, x / lanes.width * tl.duration)) }

    // Lane labels.
    Column {
        x: 0; y: 10 + 26
        width: 78
        spacing: 6
        component LaneLabel: Item {
            property string icon
            property string text
            property bool present: true
            width: 78
            Row {
                x: 16
                anchors.verticalCenter: parent.verticalCenter
                spacing: 6
                opacity: parent.present ? 1 : 0.45
                Icon { name: parent.parent.icon; size: 14; color: Theme.dim; anchors.verticalCenter: parent.verticalCenter }
                Text { text: parent.parent.text; color: Theme.muted; font.pixelSize: 11; font.weight: Font.DemiBold; anchors.verticalCenter: parent.verticalCenter }
            }
        }
        LaneLabel { height: 58; icon: "video"; text: "Video" }
        LaneLabel { height: 34; icon: "speaker"; text: "System"; present: tl.session.hasSystem }
        LaneLabel { height: 34; icon: "mic"; text: "Mic"; present: tl.session.hasMic }
    }

    Item {
        id: lanes
        x: 78 + 14
        y: 10
        width: tl.width - x - 22
        height: lanesCol.implicitHeight

        Column {
            id: lanesCol
            width: parent.width
            spacing: 6

            // Ruler: ticks every second (or 2 / 5 s when cramped), labels on the majors.
            Canvas {
                id: ruler
                width: parent.width
                height: 20
                onWidthChanged: requestPaint()
                Connections { target: tl.session; function onDurationChanged() { ruler.requestPaint() } }
                onPaint: {
                    const x = getContext("2d")
                    x.reset()
                    const D = tl.duration, W = width
                    if (W <= 0 || D <= 0.001) return
                    const pps = W / D
                    const major = pps > 70 ? 1 : pps > 30 ? 2 : pps > 12 ? 5 : pps > 5 ? 10 : 30
                    const minor = major / (pps * major > 120 ? 4 : 2)
                    x.font = "10px '" + Theme.mono + "'"
                    for (let i = 0; i * minor <= D + 1e-6; i++) {
                        const t = i * minor
                        const px = Math.round(t / D * (W - 1))
                        const isMajor = Math.abs(t / major - Math.round(t / major)) < 1e-6
                        const h = isMajor ? 8 : 4
                        x.fillStyle = Qt.rgba(1, 1, 1, 0.28)
                        x.fillRect(px, height - h, 1, h)
                        if (isMajor) {
                            x.fillStyle = Qt.rgba(1, 1, 1, 0.5)
                            x.textAlign = t === 0 ? "left" : px > W - 30 ? "right" : "center"
                            x.fillText(Math.round(t) + "s", px, 10)
                        }
                    }
                }
            }

            // Filmstrip: one frame per cell, picked evenly from the strip the session made.
            Rectangle {
                id: film
                width: parent.width
                height: 58
                radius: 6
                color: "black"
                clip: true
                readonly property real aspect: tl.session.videoHeight > 0 ? tl.session.videoWidth / tl.session.videoHeight : 16 / 9
                readonly property real cellW: height * aspect
                readonly property int cells: Math.max(1, Math.ceil(width / cellW))
                Repeater {
                    model: tl.session.filmstrip !== "" ? film.cells : 0
                    delegate: Item {
                        required property int index
                        x: Math.round(index * film.cellW)
                        width: Math.ceil(film.cellW)
                        height: film.height
                        clip: true
                        readonly property int frame: Math.min(tl.session.filmstripFrames - 1,
                            Math.floor((index + 0.5) / film.cells * tl.session.filmstripFrames))
                        Image {
                            source: tl.session.filmstrip
                            height: parent.height
                            width: film.cellW * tl.session.filmstripFrames
                            x: -parent.frame * film.cellW
                            smooth: true
                            asynchronous: true
                        }
                        Rectangle { width: 1; height: parent.height; color: Qt.rgba(0, 0, 0, 0.5) }
                    }
                }
            }

            Wave { values: tl.session.systemWave; barColor: "#5ab8ff"; present: tl.session.hasSystem }
            Wave { values: tl.session.micWave; barColor: Theme.green; present: tl.session.hasMic }
        }

        // Shaded parts outside the range.
        Rectangle {
            y: 26; height: parent.height - 26
            width: tl.tToX(tl.session.start)
            radius: 6
            color: Qt.rgba(8 / 255, 9 / 255, 13 / 255, 0.68)
        }
        Rectangle {
            y: 26; height: parent.height - 26
            x: tl.tToX(tl.session.end)
            width: parent.width - x
            radius: 6
            color: Qt.rgba(8 / 255, 9 / 255, 13 / 255, 0.68)
        }

        // Click / drag anywhere: seek; inside the range (below the ruler): move it.
        MouseArea {
            id: area
            anchors.fill: parent
            anchors.leftMargin: -14
            anchors.rightMargin: -14
            property string mode: ""
            property real offset: 0
            preventStealing: true
            cursorShape: mode === "move" ? Qt.ClosedHandCursor : Qt.IBeamCursor
            function localT(mx) { return tl.xToT(mx - 14) }
            onPressed: (m) => {
                const t = localT(m.x)
                if (m.y >= 26 && t > tl.session.start && t < tl.session.end) {
                    mode = "move"
                    offset = t - tl.session.start
                } else {
                    mode = "seek"
                    tl.seek(t)
                }
            }
            onPositionChanged: (m) => {
                const t = localT(m.x)
                if (mode === "move") {
                    tl.session.moveRange(t - offset)
                    tl.seek(Math.max(tl.session.start, Math.min(tl.session.end, tl.cur)))
                } else if (mode === "seek") {
                    tl.seek(t)
                }
            }
            onReleased: mode = ""
            onDoubleClicked: (m) => {
                const t = localT(m.x)
                if (t >= tl.session.start && t <= tl.session.end) tl.playRange()
            }
        }

        // The range: amber frame, handles outside it, its length on top.
        Item {
            id: win
            x: tl.tToX(tl.session.start)
            width: tl.tToX(tl.session.end) - x
            y: 24
            height: parent.height - 24 + 2
            Rectangle { width: parent.width; height: 2; color: Theme.amber }
            Rectangle { y: parent.height - 2; width: parent.width; height: 2; color: Theme.amber }

            component Handle: Rectangle {
                id: h
                property bool isLeft: true
                property bool dragging: hma.pressed
                y: -2
                width: 14
                height: parent.height + 4
                color: dragging || hma.containsMouse ? Qt.lighter(Theme.amber, 1.1) : Theme.amber
                topLeftRadius: isLeft ? 6 : 0
                bottomLeftRadius: isLeft ? 6 : 0
                topRightRadius: isLeft ? 0 : 6
                bottomRightRadius: isLeft ? 0 : 6
                Rectangle { anchors.centerIn: parent; width: 3; height: 22; radius: 2; color: Qt.rgba(0, 0, 0, 0.45) }
                MouseArea {
                    id: hma
                    anchors.fill: parent
                    anchors.margins: -3
                    hoverEnabled: true
                    preventStealing: true
                    cursorShape: Qt.SizeHorCursor
                    onPositionChanged: (m) => {
                        if (!pressed) return
                        const p = mapToItem(lanes, m.x, m.y)
                        const t = tl.xToT(p.x)
                        tl.seek(h.isLeft ? tl.session.setStart(t) : tl.session.setEnd(t))
                    }
                }
            }
            Handle { x: -14; isLeft: true }
            Handle { x: parent.width; isLeft: false }

            Rectangle {
                anchors.horizontalCenter: parent.horizontalCenter
                y: -24
                width: lenText.implicitWidth + 12
                height: 16
                radius: 4
                color: Theme.amber
                Text {
                    id: lenText
                    anchors.centerIn: parent
                    text: tl.session.time(tl.session.end - tl.session.start)
                    color: "#1a1200"
                    font.family: Theme.mono
                    font.pixelSize: 10
                    font.weight: Font.DemiBold
                }
            }
        }

        // Playhead.
        Item {
            x: tl.tToX(tl.cur)
            height: parent.height + 4
            Rectangle { x: -1; y: 14; width: 2; height: parent.height - 14; color: "white" }
            Shape {
                x: -7
                preferredRendererType: Shape.CurveRenderer
                ShapePath {
                    strokeColor: "transparent"
                    fillColor: "white"
                    startX: 0; startY: 0
                    PathLine { x: 14; y: 0 }
                    PathLine { x: 14; y: 9.6 }
                    PathLine { x: 7; y: 16 }
                    PathLine { x: 0; y: 9.6 }
                    PathLine { x: 0; y: 0 }
                }
            }
        }
    }

    // An audio lane: one bar per slice, centred.
    component Wave: Rectangle {
        id: wave
        property var values: []
        property color barColor
        property bool present: true
        width: lanesCol.width
        height: 34
        radius: 6
        color: Qt.rgba(1, 1, 1, 0.035)
        Text {
            visible: !wave.present
            anchors.centerIn: parent
            text: "No track"
            color: Theme.dim
            font.pixelSize: 11
        }
        Canvas {
            id: waveCanvas
            anchors.fill: parent
            visible: wave.present
            onWidthChanged: requestPaint()
            Connections { target: wave; function onValuesChanged() { waveCanvas.requestPaint() } }
            onPaint: {
                const x = getContext("2d")
                x.reset()
                const v = wave.values
                if (!v || v.length === 0) return
                const bw = 2, gap = 1, n = Math.floor(width / (bw + gap)), mid = height / 2
                // Scaled to the loudest peak, so quiet tracks still show their shape.
                let top = 0
                for (let j = 0; j < v.length; j++) top = Math.max(top, v[j])
                const gain = 1 / Math.max(top, 0.1)
                x.fillStyle = wave.barColor
                for (let i = 0; i < n; i++) {
                    // Peak over the slices this bar covers.
                    const a = Math.floor(i / n * v.length), b = Math.max(a + 1, Math.floor((i + 1) / n * v.length))
                    let p = 0
                    for (let j = a; j < b && j < v.length; j++) p = Math.max(p, v[j])
                    const h = Math.max(1, Math.min(1, p * gain) * (height - 6))
                    x.fillRect(i * (bw + gap), mid - h / 2, bw, h)
                }
            }
        }
    }
}
