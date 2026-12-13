pragma Singleton
import QtQuick

// Colours, sizes and fonts from docs/01-design/shared.css.
QtObject {
    // Surfaces
    readonly property color bg: "#0d0e12"
    readonly property color panel: Qt.rgba(20 / 255, 22 / 255, 29 / 255, 0.9)
    readonly property color panelSolid: "#15171e"
    readonly property color panel2: "#1c1f28"
    readonly property color panel3: "#242834"
    readonly property color line: Qt.rgba(1, 1, 1, 0.07)
    readonly property color line2: Qt.rgba(1, 1, 1, 0.13)

    // Text
    readonly property color text: "#e9ebf1"
    readonly property color muted: "#959cab"
    readonly property color dim: "#646b7a"

    // Accents
    readonly property color accent: "#7c6cff"
    readonly property color accent2: "#a99dff"
    readonly property color accentSoft: Qt.rgba(124 / 255, 108 / 255, 1, 0.18)
    readonly property color red: "#ff4d5e"
    readonly property color amber: "#ffb02e"
    readonly property color green: "#3ddc97"
    // Destructive actions and errors in text (lighter than `red`, readable on panels).
    readonly property color danger: "#ff8592"
    // GIFs: their badge, progress and Convert popover.
    readonly property color gif: "#ffc65c"

    // The dim over the frozen screens around a selection.
    function overlayDim(alpha) {
        return Qt.rgba(6 / 255, 8 / 255, 14 / 255, alpha)
    }

    // Hover / pressed washes
    readonly property color hover: Qt.rgba(1, 1, 1, 0.08)
    readonly property color hover2: Qt.rgba(1, 1, 1, 0.13)

    // Colour per mode: tint (icon/outline) and tint background.
    readonly property var modes: ({
        "screenshot": { tint: "#a99dff", bg: Qt.rgba(124 / 255, 108 / 255, 1, 0.18) },
        "record":     { tint: "#ff7a87", bg: Qt.rgba(1, 77 / 255, 94 / 255, 0.16) },
        "ocr":        { tint: "#6cc4ff", bg: Qt.rgba(63 / 255, 167 / 255, 1, 0.16) },
        "colour":     { tint: "#ffc65c", bg: Qt.rgba(1, 176 / 255, 46 / 255, 0.16) }
    })

    // A pixel count with thousands separators: 12,480.
    function px(n) {
        return Number(n).toLocaleString(Qt.locale("en_US"), "f", 0)
    }

    // Shape
    readonly property int radius: 12
    readonly property int radiusSmall: 8

    // Type
    readonly property string sans: "Inter"
    readonly property string mono: "JetBrains Mono"
    readonly property int fontSize: 13
    readonly property int fontSmall: 12

    // Motion
    readonly property int fast: 120
    readonly property int toastMs: 2400
}
