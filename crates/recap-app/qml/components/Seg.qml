import QtQuick
import QtQuick.Controls.Basic
import Recap

// Segmented control (`.seg` in shared.css): one of a few options.
Rectangle {
    id: seg
    property var options: []        // [{ v, l }]
    property var current
    // Share the width evenly (`.seg.full`).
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
                    color: sb.on || sb.hovered ? Theme.text : Theme.muted
                    font.weight: Font.Medium
                    horizontalAlignment: Text.AlignHCenter
                    verticalAlignment: Text.AlignVCenter
                }
            }
        }
    }
}
