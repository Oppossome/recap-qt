import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Dialogs
import QtQuick.Shapes
import Recap

// The Beautify panel and Export (FEATURES › 03): gradient presets and custom colours,
// angle, padding, corners, shadow, aspect ratio; format, scale, output size, Save.
// Everything reads from and writes to the window's EditorSession.
Rectangle {
    id: panel

    required property var session

    color: Theme.panelSolid
    Rectangle { anchors.left: parent.left; width: 1; height: parent.height; color: Theme.line }

    // ----- controls (shared.css) --------------------------------------------------------

    component Label: Text {
        color: Theme.dim
        font.pixelSize: 11
        font.weight: Font.DemiBold
        font.letterSpacing: 0.55
        font.capitalization: Font.AllUppercase
        bottomPadding: 10
    }

    component Section: Column {
        default property alias content: inner.data
        property bool beautify: true
        width: panel.width - 1
        x: 1
        opacity: beautify && !panel.session.beautify ? 0.35 : 1
        enabled: !beautify || panel.session.beautify
        Column {
            id: inner
            x: 18
            width: parent.width - 36
            topPadding: 16
            bottomPadding: 16
            spacing: 6
        }
        Rectangle { width: parent.width; height: 1; color: Theme.line }
    }

    // A labelled slider with its value (`.side .row`).
    component SliderRow: Row {
        id: sr
        property string label
        property real from: 0
        property real to: 100
        property real value
        property string unit: ""
        signal moved(real v)
        width: parent.width
        height: 30
        spacing: 10
        Text { width: 72; text: sr.label; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
        Slider {
            id: slider
            width: parent.width - 72 - 36 - 2 * parent.spacing
            anchors.verticalCenter: parent.verticalCenter
            from: sr.from
            to: sr.to
            stepSize: 1
            value: sr.value
            onMoved: sr.moved(value)
            background: Rectangle {
                x: slider.leftPadding
                y: slider.topPadding + slider.availableHeight / 2 - height / 2
                width: slider.availableWidth
                height: 4
                radius: 2
                color: Qt.rgba(1, 1, 1, 0.14)
            }
            handle: Rectangle {
                x: slider.leftPadding + slider.visualPosition * (slider.availableWidth - width)
                y: slider.topPadding + slider.availableHeight / 2 - height / 2
                width: 14; height: 14; radius: 7
                color: "white"
            }
        }
        Text {
            width: 36
            horizontalAlignment: Text.AlignRight
            anchors.verticalCenter: parent.verticalCenter
            text: Math.round(sr.value) + sr.unit
            color: Theme.muted
            font.family: Theme.mono
            font.pixelSize: 12
        }
    }

    // Segmented buttons (`.seg`).
    component Seg: Rectangle {
        id: seg
        property var options: []        // [{ v, l }]
        property var current
        property bool fill: false
        signal picked(var v)
        implicitWidth: segRow.implicitWidth + 4
        implicitHeight: 30
        radius: Theme.radiusSmall
        color: Qt.rgba(1, 1, 1, 0.06)
        Row {
            id: segRow
            x: 2; y: 2
            spacing: 2
            Repeater {
                model: seg.options
                delegate: AbstractButton {
                    id: sb
                    required property var modelData
                    readonly property bool on: seg.current === modelData.v
                    implicitWidth: seg.fill ? (seg.width - 4 - (seg.options.length - 1) * 2) / seg.options.length : sbl.implicitWidth + 20
                    implicitHeight: 26
                    hoverEnabled: true
                    focusPolicy: Qt.NoFocus
                    onClicked: seg.picked(modelData.v)
                    background: Rectangle { radius: 6; color: sb.on ? Theme.panel3 : "transparent" }
                    contentItem: Text {
                        id: sbl
                        text: sb.modelData.l
                        color: sb.on ? Theme.text : sb.hovered ? Theme.text : Theme.muted
                        font.weight: Font.Medium
                        horizontalAlignment: Text.AlignHCenter
                        verticalAlignment: Text.AlignVCenter
                    }
                }
            }
        }
    }

    // ----- content ------------------------------------------------------------------------

    Flickable {
        anchors.fill: parent
        contentHeight: content.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }

        Column {
            id: content
            width: panel.width

            // Header: Beautify + switch.
            Item {
                width: parent.width
                height: 54
                Row {
                    anchors.left: parent.left
                    anchors.leftMargin: 18
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 8
                    Icon { name: "sparkles"; size: 18; color: Theme.accent2; anchors.verticalCenter: parent.verticalCenter }
                    Text { text: "Beautify"; color: Theme.text; font.pixelSize: 14; font.weight: Font.Bold; anchors.verticalCenter: parent.verticalCenter }
                }
                // On / off (`.switch`): a fixed 34 × 20 toggle.
                Rectangle {
                    id: onSwitch
                    readonly property bool checked: panel.session.beautify
                    anchors.right: parent.right
                    anchors.rightMargin: 18
                    anchors.verticalCenter: parent.verticalCenter
                    width: 34; height: 20; radius: 10
                    color: checked ? Theme.accent : Qt.rgba(1, 1, 1, 0.15)
                    Behavior on color { ColorAnimation { duration: 150 } }
                    Rectangle {
                        x: onSwitch.checked ? 17 : 3; y: 3
                        width: 14; height: 14; radius: 7
                        color: "white"
                        Behavior on x { NumberAnimation { duration: 150 } }
                    }
                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onClicked: panel.session.beautify = !onSwitch.checked
                    }
                }
                Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.line }
            }

            Section {
                Label { text: "Background" }
                Grid {
                    columns: 6
                    spacing: 7
                    Repeater {
                        model: 12
                        delegate: Item {
                            id: sw
                            required property int index
                            readonly property var cs: panel.session.presetColours(index).split(" ")
                            readonly property bool on: panel.session.preset === index
                            width: (panel.width - 36 - 5 * 7) / 6
                            height: width
                            // Selected ring.
                            Rectangle {
                                visible: sw.on
                                anchors.centerIn: parent
                                width: parent.width + 8; height: width; radius: 11
                                color: Theme.accent2
                                Rectangle { anchors.centerIn: parent; width: parent.width - 4; height: width; radius: 10; color: Theme.panelSolid }
                            }
                            Shape {
                                anchors.fill: parent
                                ShapePath {
                                    strokeColor: Qt.rgba(1, 1, 1, 0.12)
                                    strokeWidth: 1
                                    fillGradient: LinearGradient {
                                        x1: 0; y1: 0; x2: sw.width; y2: sw.height
                                        GradientStop { position: 0; color: sw.cs[0] }
                                        GradientStop { position: 1; color: sw.cs[1] }
                                    }
                                    PathRectangle { x: 0.5; y: 0.5; width: sw.width - 1; height: sw.height - 1; radius: 8 }
                                }
                            }
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: panel.session.applyPreset(sw.index)
                            }
                        }
                    }
                }
                Row {
                    topPadding: 6
                    spacing: 8
                    Text { width: 72; text: "Custom"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                    ColourChip { which: 1 }
                    Text { text: "→"; color: Theme.dim; anchors.verticalCenter: parent.verticalCenter }
                    ColourChip { which: 2 }
                }
                SliderRow {
                    label: "Angle"; from: 0; to: 360; unit: "°"
                    value: panel.session.angle
                    onMoved: (v) => panel.session.angle = v
                }
            }

            Section {
                Label { text: "Frame" }
                SliderRow {
                    label: "Padding"; from: 0; to: 160
                    value: panel.session.padding
                    onMoved: (v) => panel.session.padding = v
                }
                SliderRow {
                    label: "Corners"; from: 0; to: 40
                    value: panel.session.cornerRadius
                    onMoved: (v) => panel.session.cornerRadius = v
                }
                SliderRow {
                    label: "Shadow"; from: 0; to: 100
                    value: panel.session.shadow
                    onMoved: (v) => panel.session.shadow = v
                }
            }

            Section {
                Label { text: "Aspect ratio" }
                Seg {
                    width: parent.width
                    fill: true
                    options: [{ v: "auto", l: "Auto" }, { v: "16:9", l: "16:9" }, { v: "4:3", l: "4:3" },
                              { v: "1:1", l: "1:1" }, { v: "9:16", l: "9:16" }]
                    current: panel.session.aspect
                    onPicked: (v) => panel.session.aspect = v
                }
            }

            Section {
                beautify: false
                Label { text: "Export" }
                Row {
                    spacing: 10
                    height: 32
                    Text { width: 72; text: "Format"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                    Seg {
                        anchors.verticalCenter: parent.verticalCenter
                        options: [{ v: "png", l: "PNG" }, { v: "jpg", l: "JPG" }]
                        current: panel.session.format
                        onPicked: (v) => panel.session.format = v
                    }
                }
                Row {
                    spacing: 10
                    height: 32
                    Text { width: 72; text: "Scale"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                    Seg {
                        anchors.verticalCenter: parent.verticalCenter
                        options: [{ v: 1, l: "1×" }, { v: 2, l: "2×" }]
                        current: panel.session.exportScale
                        onPicked: (v) => panel.session.exportScale = v
                    }
                }
                Text {
                    topPadding: 6
                    text: panel.session.outputSize ? "Output  " + panel.session.outputSize + " px" : ""
                    color: Theme.muted
                    font.family: Theme.mono
                    font.pixelSize: 12
                }
                AbstractButton {
                    id: saveWide
                    width: parent.width
                    height: 36
                    enabled: panel.session.hasImage
                    opacity: enabled ? 1 : 0.4
                    hoverEnabled: true
                    focusPolicy: Qt.NoFocus
                    onClicked: panel.session.save()
                    background: Rectangle { radius: Theme.radiusSmall; color: saveWide.hovered ? Qt.lighter(Theme.accent, 1.1) : Theme.accent }
                    contentItem: Item {
                        Row {
                            anchors.centerIn: parent
                            spacing: 7
                            Icon { name: "save"; size: 16; color: "white"; anchors.verticalCenter: parent.verticalCenter }
                            Text { text: "Save " + panel.session.format.toUpperCase(); color: "white"; font.weight: Font.Medium; anchors.verticalCenter: parent.verticalCenter }
                        }
                    }
                }
            }
        }
    }

    // A custom gradient colour (opens the colour dialog).
    component ColourChip: Rectangle {
        id: chip
        property int which: 1
        readonly property string value: which === 1 ? panel.session.colour1 : panel.session.colour2
        width: 30; height: 26; radius: 6
        color: value
        border.color: Qt.rgba(1, 1, 1, 0.2)
        MouseArea {
            anchors.fill: parent
            cursorShape: Qt.PointingHandCursor
            onClicked: {
                colourDialog.which = chip.which
                colourDialog.selectedColor = chip.value
                colourDialog.open()
            }
        }
    }

    ColorDialog {
        id: colourDialog
        property int which: 1
        title: which === 1 ? "Gradient start" : "Gradient end"
        onAccepted: {
            const hex = selectedColor.toString().slice(0, 7)
            if (which === 1) panel.session.colour1 = hex
            else panel.session.colour2 = hex
        }
    }
}
