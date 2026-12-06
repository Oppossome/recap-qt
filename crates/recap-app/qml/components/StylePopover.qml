import QtQuick
import QtQuick.Shapes
import Recap

// Colour & stroke popover (`.pop.style-pop` in shared.css): the 9-colour palette, a custom
// colour, and Thin / Medium / Thick. Changes apply to the selected annotation too.
Rectangle {
    id: pop

    // The Overlay singleton or an EditorSession (see AnnotationTools).
    required property var target
    property bool open: false
    property bool customOpen: false

    readonly property var colours: ["#ff4d5e", "#ff9f1a", "#ffd23f", "#3ddc97", "#3fa7ff",
        "#a66bff", "#ff6fae", "#ffffff", "#111318"]
    readonly property var sizes: [{ v: 2, l: "Thin" }, { v: 4, l: "Medium" }, { v: 8, l: "Thick" }]
    readonly property bool customColour: colours.indexOf(pop.target.colour) < 0

    onOpenChanged: if (!open) customOpen = false
    // Implicit: the Popup that holds this (AnnotationTools) sizes itself from these.
    implicitWidth: 220
    implicitHeight: column.implicitHeight + 24
    radius: Theme.radius
    color: Theme.panelSolid
    border.color: Theme.line

    // Clicks inside the popover never reach the capture tool underneath.
    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
        onPressed: (m) => m.accepted = true
    }

    component Label: Text {
        color: Theme.dim
        font.pixelSize: 11
        font.weight: Font.DemiBold
        font.letterSpacing: 0.4
        font.capitalization: Font.AllUppercase
    }

    // A slider strip for the custom colour; `value` is 0–1.
    component Strip: Rectangle {
        id: strip
        property real value: 0
        signal moved(real v)
        width: parent.width
        height: 14
        radius: 7
        border.color: Qt.rgba(1, 1, 1, 0.18)
        Rectangle {
            x: strip.value * (strip.width - width)
            anchors.verticalCenter: parent.verticalCenter
            width: 14; height: 14; radius: 7
            color: "transparent"
            border.color: "white"
            border.width: 2
        }
        MouseArea {
            anchors.fill: parent
            function pick(x) { strip.moved(Math.max(0, Math.min(1, x / width))) }
            onPressed: (m) => pick(m.x)
            onPositionChanged: (m) => pick(m.x)
        }
    }

    component Swatch: Item {
        id: sw
        property color fill
        property bool on: false
        signal picked()
        default property alias content: inner.data
        width: 28; height: 28
        // Selected ring: panel gap then accent.
        Rectangle {
            anchors.centerIn: parent
            visible: sw.on
            width: 36; height: 36; radius: 18
            color: Theme.accent2
            Rectangle { anchors.centerIn: parent; width: 32; height: 32; radius: 16; color: Theme.panelSolid }
        }
        Rectangle {
            id: inner
            anchors.fill: parent
            radius: 14
            color: sw.fill
            border.color: Qt.rgba(1, 1, 1, 0.18)
            border.width: 1
        }
        MouseArea {
            anchors.fill: parent
            cursorShape: Qt.PointingHandCursor
            onClicked: sw.picked()
        }
    }

    Column {
        id: column
        x: 12
        y: 12
        width: parent.width - 24
        spacing: 8

        Label { text: "Colour" }

        Grid {
            columns: 5
            spacing: 8
            Repeater {
                model: pop.colours
                delegate: Swatch {
                    required property string modelData
                    fill: modelData
                    on: pop.target.colour === modelData
                    onPicked: pop.target.setColour(modelData)
                }
            }
            Swatch {
                fill: "transparent"
                on: pop.customColour
                onPicked: pop.customOpen = !pop.customOpen
                Shape {
                    anchors.fill: parent
                    ShapePath {
                        strokeColor: "transparent"
                        fillGradient: ConicalGradient {
                            centerX: 14; centerY: 14
                            GradientStop { position: 0.0; color: "#ff4d5e" }
                            GradientStop { position: 0.2; color: "#ffd23f" }
                            GradientStop { position: 0.4; color: "#3ddc97" }
                            GradientStop { position: 0.6; color: "#3fa7ff" }
                            GradientStop { position: 0.8; color: "#a66bff" }
                            GradientStop { position: 1.0; color: "#ff4d5e" }
                        }
                        PathAngleArc {
                            centerX: 14; centerY: 14
                            radiusX: 14; radiusY: 14
                            startAngle: 0; sweepAngle: 360
                        }
                    }
                }
            }
        }

        // Custom colour: pick a hue, then how light it is.
        Column {
            id: custom
            visible: pop.customOpen
            width: parent.width
            spacing: 6
            topPadding: 2

            property real hue: pop.target.colour ? Qt.lighter(pop.target.colour, 1.0).hsvHue : 0
            property real light: 0.5
            function apply() {
                // light 0 → dark shade, 0.5 → full colour, 1 → pale tint.
                const s = light <= 0.5 ? 0.85 : 0.85 * (1 - (light - 0.5) * 1.6)
                const v = light <= 0.5 ? 0.25 + light * 1.5 : 1
                pop.target.setColour(Qt.hsva(Math.max(0, hue), s, v, 1).toString())
            }

            Strip {
                value: Math.max(0, custom.hue)
                gradient: Gradient {
                    orientation: Gradient.Horizontal
                    GradientStop { position: 0.0; color: "#ff0000" }
                    GradientStop { position: 0.17; color: "#ffff00" }
                    GradientStop { position: 0.33; color: "#00ff00" }
                    GradientStop { position: 0.5; color: "#00ffff" }
                    GradientStop { position: 0.67; color: "#0000ff" }
                    GradientStop { position: 0.83; color: "#ff00ff" }
                    GradientStop { position: 1.0; color: "#ff0000" }
                }
                onMoved: (v) => { custom.hue = v; custom.apply() }
            }
            Strip {
                value: custom.light
                gradient: Gradient {
                    orientation: Gradient.Horizontal
                    GradientStop { position: 0.0; color: Qt.hsva(Math.max(0, custom.hue), 0.85, 0.25, 1) }
                    GradientStop { position: 0.5; color: Qt.hsva(Math.max(0, custom.hue), 0.85, 1, 1) }
                    GradientStop { position: 1.0; color: Qt.hsva(Math.max(0, custom.hue), 0.05, 1, 1) }
                }
                onMoved: (v) => { custom.light = v; custom.apply() }
            }
        }

        Item { width: 1; height: 6 }
        Label { text: "Stroke" }

        Row {
            spacing: 6
            Repeater {
                model: pop.sizes
                delegate: Rectangle {
                    id: sz
                    required property var modelData
                    readonly property bool on: pop.target.strokeSize === modelData.v
                    width: (column.width - 12) / 3
                    height: 50
                    radius: Theme.radiusSmall
                    color: on ? Theme.accentSoft : area.containsMouse ? Theme.hover : Qt.rgba(1, 1, 1, 0.05)
                    Column {
                        anchors.centerIn: parent
                        spacing: 6
                        Item {
                            width: parent.width; height: 15
                            Rectangle {
                                anchors.centerIn: parent
                                width: 3 + sz.modelData.v * 1.5
                                height: width
                                radius: width / 2
                                color: label.color
                            }
                        }
                        Text {
                            id: label
                            text: sz.modelData.l
                            color: sz.on ? Theme.text : Theme.muted
                            font.pixelSize: 11
                        }
                    }
                    MouseArea {
                        id: area
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: pop.target.setStrokeSize(sz.modelData.v)
                    }
                }
            }
        }
    }
}
