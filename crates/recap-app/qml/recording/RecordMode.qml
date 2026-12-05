import QtQuick
import QtQuick.Shapes
import Recap

// Recording (04) on one live screen: choose an area (drag, click a window, Space), a
// 3-second countdown, then the border and control bar while recording. While recording
// the window only takes input on the control bar, so the area stays usable.
Item {
    id: mode

    property int screenIndex: 0
    // The overlay window's name (input region, keyboard).
    property string windowName

    readonly property string phase: Overlay.recPhase
    readonly property bool choosing: phase === "select"
    readonly property bool counting: phase === "countdown"
    readonly property bool recording: phase === "live" || phase === "paused" || phase === "saving"
    readonly property bool paused: phase === "paused"
    readonly property bool mine: Overlay.activeScreen === screenIndex
    readonly property bool pointerHere: Overlay.pointerScreen === screenIndex
    readonly property bool hovering: choosing && pointerHere && Overlay.hoverLabel !== "" && !mine
    readonly property rect sel: Overlay.selection
    readonly property rect hole: mine ? sel : hovering ? Overlay.hoverRect : Qt.rect(0, 0, 0, 0)
    readonly property color red: "#ff4d5e"
    readonly property color tint: "#ff7a87"
    readonly property color dim: Qt.rgba(6 / 255, 8 / 255, 14 / 255, 0.45)

    Keys.onPressed: (e) => {
        const ctrl = e.modifiers & Qt.ControlModifier
        if (e.key === Qt.Key_Escape) {
            Overlay.escape()
        } else if (e.key === Qt.Key_Space) {
            if (choosing) Overlay.selectFull(Overlay.pointerScreen >= 0 ? Overlay.pointerScreen : screenIndex)
            else if (counting) Overlay.recordBegin()
            else if (recording) Overlay.recordTogglePause()
        } else if (ctrl && (e.key === Qt.Key_Return || e.key === Qt.Key_Enter) && recording) {
            Overlay.recordStop()
        } else {
            return
        }
        e.accepted = true
    }

    // Dim outside the area while choosing and counting down.
    Item {
        anchors.fill: parent
        visible: mode.choosing || mode.counting
        readonly property rect h: mode.hole
        readonly property bool none: h.width <= 0 || h.height <= 0
        Rectangle { color: mode.dim; width: parent.width; height: parent.none ? parent.height : parent.h.y }
        Rectangle { visible: !parent.none; color: mode.dim; y: parent.h.y + parent.h.height; width: parent.width; height: parent.height - y }
        Rectangle { visible: !parent.none; color: mode.dim; y: parent.h.y; width: parent.h.x; height: parent.h.height }
        Rectangle { visible: !parent.none; color: mode.dim; x: parent.h.x + parent.h.width; y: parent.h.y; width: parent.width - x; height: parent.h.height }
    }

    // Choosing: crosshair guides, the window under the pointer, the dragged area.
    Item {
        anchors.fill: parent
        visible: mode.choosing && Overlay.crosshairGuides && mode.pointerHere && !mode.mine
        Rectangle { x: 0; y: Math.round(Overlay.pointer.y); width: parent.width; height: 1; color: Qt.rgba(1, 122 / 255, 135 / 255, 0.45) }
        Rectangle { x: Math.round(Overlay.pointer.x); y: 0; width: 1; height: parent.height; color: Qt.rgba(1, 122 / 255, 135 / 255, 0.45) }
    }
    Shape {
        visible: mode.hovering
        anchors.fill: parent
        ShapePath {
            strokeColor: mode.tint
            strokeWidth: 2
            fillColor: "transparent"
            strokeStyle: ShapePath.DashLine
            dashPattern: [3, 2.5]
            PathRectangle { x: Overlay.hoverRect.x; y: Overlay.hoverRect.y; width: Overlay.hoverRect.width; height: Overlay.hoverRect.height }
        }
    }
    SizeLabel {
        visible: mode.hovering
        region: Overlay.hoverRect
        text: Overlay.hoverLabel
    }
    Rectangle {
        visible: mode.choosing && mode.mine
        x: mode.sel.x - 1; y: mode.sel.y - 1
        width: mode.sel.width + 2; height: mode.sel.height + 2
        color: "transparent"
        border.color: mode.tint
        border.width: 2
    }
    SizeLabel {
        visible: (mode.choosing || mode.counting) && mode.mine
        region: mode.sel
        text: Overlay.sizeLabel
    }

    MouseArea {
        anchors.fill: parent
        enabled: mode.choosing || mode.counting
        hoverEnabled: true
        acceptedButtons: Qt.LeftButton
        cursorShape: mode.counting ? Qt.PointingHandCursor : Qt.CrossCursor
        onPositionChanged: (m) => Overlay.pointerMoved(mode.screenIndex, m.x, m.y, false)
        onPressed: (m) => {
            mode.forceActiveFocus()
            // A click during the countdown starts now.
            if (mode.counting) Overlay.recordBegin()
            else Overlay.pointerPressed(mode.screenIndex, m.x, m.y)
        }
        onReleased: (m) => { if (mode.choosing) Overlay.pointerReleased(mode.screenIndex, m.x, m.y) }
    }

    // Border with corner brackets, 4 px outside the area so it is not recorded. Dashed and
    // moving during the countdown and while paused.
    Item {
        id: border
        visible: mode.mine && (mode.counting || mode.recording)
        readonly property real g: 4
        readonly property bool dashed: mode.counting || mode.paused
        readonly property color colour: mode.paused ? Theme.amber : mode.red
        x: mode.sel.x - g
        y: mode.sel.y - g
        width: mode.sel.width + 2 * g
        height: mode.sel.height + 2 * g
        property real offset: 0
        NumberAnimation on offset {
            running: border.visible && border.dashed
            from: 0; to: -14; duration: 560; loops: Animation.Infinite
        }
        Shape {
            anchors.fill: parent
            ShapePath {
                strokeColor: border.colour
                strokeWidth: 2
                fillColor: "transparent"
                strokeStyle: border.dashed ? ShapePath.DashLine : ShapePath.SolidLine
                dashPattern: [4, 3]
                dashOffset: border.offset
                PathRectangle { x: 0; y: 0; width: border.width; height: border.height }
            }
            // Corner brackets.
            ShapePath {
                id: brackets
                readonly property real l: Math.min(22, border.width / 4, border.height / 4)
                strokeColor: border.colour
                strokeWidth: 5
                fillColor: "transparent"
                capStyle: ShapePath.RoundCap
                PathMove { x: 0; y: brackets.l }
                PathLine { x: 0; y: 0 }
                PathLine { x: brackets.l; y: 0 }
                PathMove { x: border.width - brackets.l; y: 0 }
                PathLine { x: border.width; y: 0 }
                PathLine { x: border.width; y: brackets.l }
                PathMove { x: 0; y: border.height - brackets.l }
                PathLine { x: 0; y: border.height }
                PathLine { x: brackets.l; y: border.height }
                PathMove { x: border.width - brackets.l; y: border.height }
                PathLine { x: border.width; y: border.height }
                PathLine { x: border.width; y: border.height - brackets.l }
            }
        }
    }

    // Countdown: big number in a ring that fills, in the middle of the area.
    Item {
        id: countdown
        visible: mode.counting && mode.mine && Overlay.recCountdown
        x: mode.sel.x + mode.sel.width / 2
        y: mode.sel.y + mode.sel.height / 2
        property real remaining: 3
        NumberAnimation on remaining {
            id: tick
            running: countdown.visible
            from: 3; to: 0; duration: 3000
            onFinished: if (mode.counting && countdown.remaining <= 0) Overlay.recordBegin()
        }
        onVisibleChanged: if (visible) { remaining = 3; tick.restart() }
        Rectangle {
            x: -54; y: -54
            width: 108; height: 108; radius: 54
            color: Qt.rgba(10 / 255, 11 / 255, 15 / 255, 0.7)
        }
        Shape {
            x: -54; y: -54
            width: 108; height: 108
            ShapePath {
                strokeColor: mode.red
                strokeWidth: 4
                fillColor: "transparent"
                capStyle: ShapePath.RoundCap
                PathAngleArc {
                    centerX: 54; centerY: 54
                    radiusX: 48; radiusY: 48
                    startAngle: -90
                    sweepAngle: 360 * (countdown.remaining - Math.floor(countdown.remaining))
                }
            }
        }
        Text {
            anchors.centerIn: parent
            anchors.verticalCenterOffset: 2
            text: Math.max(1, Math.ceil(countdown.remaining))
            color: "white"
            font.pixelSize: 46
            font.weight: Font.ExtraBold
        }
        Text {
            anchors.horizontalCenter: parent.horizontalCenter
            y: 54 + 14
            text: "Click or Space to start now"
            color: Qt.rgba(1, 1, 1, 0.8)
            font.pixelSize: 12
            font.weight: Font.Medium
        }
    }

    // PAUSED above the area.
    Rectangle {
        visible: mode.mine && mode.paused
        x: mode.sel.x
        y: mode.sel.y > 30 ? mode.sel.y - 26 : mode.sel.y + 8
        width: pausedText.implicitWidth + 16
        height: 20
        radius: 5
        color: Theme.amber
        Text {
            id: pausedText
            anchors.centerIn: parent
            text: "PAUSED"
            color: "#1a1200"
            font.pixelSize: 11
            font.weight: Font.Bold
            font.letterSpacing: 0.9
        }
    }

    ControlBar {
        id: bar
        visible: mode.mine && mode.recording
        readonly property real m: 14
        readonly property real below: mode.sel.y + mode.sel.height + m
        readonly property real above: mode.sel.y - height - m
        x: Math.max(8, Math.min(mode.width - width - 8, mode.sel.x + mode.sel.width / 2 - width / 2))
        // Under the area; above it; inside it as a last resort (then it is recorded).
        y: below + height <= mode.height - 8 ? below
            : above >= 8 ? above
            : mode.sel.y + mode.sel.height - height - m
        onClickedBar: mode.forceActiveFocus()
    }

    // While recording only the control bar takes the pointer; the rest passes through to
    // the apps being recorded.
    readonly property rect inputRegion: mode.mine && mode.recording && bar.visible
        ? Qt.rect(bar.x, bar.y, bar.width, bar.height) : Qt.rect(0, 0, 0, 0)
    onInputRegionChanged: Overlay.setInputRegion(windowName, inputRegion.x, inputRegion.y,
                                                 inputRegion.width, inputRegion.height)

    // The timer, size and meters.
    Timer {
        interval: 100
        repeat: true
        running: mode.mine && mode.recording
        onTriggered: Overlay.recordTick()
    }

    // Choosing: what to do, and the audio for this recording.
    HintBar {
        visible: mode.choosing && Overlay.focusScreen === mode.screenIndex
        HintBar.Hint { icon: "video"; text: "Record"; strong: true }
        HintBar.Hint { text: "Drag an area or click a window"; visible: Overlay.canSnap }
        HintBar.Hint { text: "Drag an area"; visible: !Overlay.canSnap }
        HintBar.Hint { key: "Space"; text: "full screen" }
        AudioChip {
            on: AppSettings.systemAudio
            iconOn: "speaker"; iconOff: "speakerOff"; text: "System"
            onToggled: AppSettings.systemAudio = !AppSettings.systemAudio
        }
        AudioChip {
            on: AppSettings.microphone
            iconOn: "mic"; iconOff: "micOff"; text: "Mic"
            onToggled: AppSettings.microphone = !AppSettings.microphone
        }
        HintBar.Hint { key: "Esc"; text: "cancel" }
    }

    // A System / Mic toggle in the hint (`.hint .chip`).
    component AudioChip: Rectangle {
        id: chip
        property bool on: false
        property string iconOn
        property string iconOff
        property string text
        signal toggled()
        anchors.verticalCenter: parent ? parent.verticalCenter : undefined
        width: chipRow.implicitWidth + 16
        height: 26
        radius: 7
        color: on ? Qt.rgba(61 / 255, 220 / 255, 151 / 255, 0.14) : "transparent"
        border.color: on ? "transparent" : Theme.line2
        Row {
            id: chipRow
            anchors.centerIn: parent
            spacing: 6
            Icon { name: chip.on ? chip.iconOn : chip.iconOff; size: 15; color: chip.on ? Theme.green : Theme.muted; anchors.verticalCenter: parent.verticalCenter }
            Text { text: chip.text; color: chip.on ? Theme.text : Theme.muted; font.pixelSize: 12; font.weight: Font.Medium; anchors.verticalCenter: parent.verticalCenter }
        }
        MouseArea {
            anchors.fill: parent
            cursorShape: Qt.PointingHandCursor
            onClicked: chip.toggled()
        }
    }
}
