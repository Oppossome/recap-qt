import QtQuick
import Recap

// The live preview (`.preview` in the mockup): the stitched image shrunk to fit, with the
// purple frame for what the region shows now, gaps as red bands and parts after a gap
// dimmed (all drawn by the stitcher), then the output size.
Rectangle {
    id: panel

    // The most height the strip may take.
    property real maxStrip: 400

    readonly property real stripWidth: 136
    readonly property real k: Overlay.scrollPreviewWidth > 0
        ? Math.min(stripWidth / Overlay.scrollPreviewWidth, maxStrip / Math.max(1, Overlay.scrollPreviewHeight)) : 0

    width: 156
    height: col.implicitHeight + 20
    radius: Theme.radius
    color: Theme.panel
    border.color: Theme.line

    Column {
        id: col
        x: 10; y: 10
        width: panel.width - 20
        spacing: 8

        Text {
            text: "PREVIEW"
            color: Theme.dim
            font.pixelSize: 11
            font.weight: Font.DemiBold
            font.letterSpacing: 0.55
        }
        Rectangle {
            width: parent.width
            height: Math.max(24, preview.height)
            radius: 6
            color: Qt.rgba(1, 1, 1, 0.04)
            clip: true
            ScrollPreview {
                id: preview
                anchors.horizontalCenter: parent.horizontalCenter
                width: Math.round(Overlay.scrollPreviewWidth * panel.k)
                height: Math.round(Overlay.scrollPreviewHeight * panel.k)
                revision: Overlay.scrollPreviewRev
            }
        }
        Column {
            width: parent.width
            spacing: 2
            Text {
                width: parent.width
                horizontalAlignment: Text.AlignHCenter
                text: Theme.px(Overlay.scrollWidth) + " × " + Theme.px(Overlay.scrollHeight)
                color: Theme.muted
                font.family: Theme.mono
                font.pixelSize: 11
                font.weight: Font.Medium
            }
            Text {
                width: parent.width
                horizontalAlignment: Text.AlignHCenter
                text: (Overlay.scrollHeight / Math.max(1, Overlay.scrollWidth)).toFixed(1) + "× taller than wide"
                color: Theme.dim
                font.pixelSize: 11
            }
        }
    }
}
