import QtQuick
import QtQuick.Controls.Basic
import Recap

// Grab text (FEATURES › 01 › Grab text), in place over one frozen screen: drag over text,
// a scan sweeps down the region, each recognised line is highlighted and the text shows
// in a panel beside it. Esc goes back to the Capture menu.
Item {
    id: mode

    property int screenIndex: 0

    // This screen has the region.
    readonly property bool mine: Overlay.ocrScreen === screenIndex && Overlay.ocrState !== ""
    readonly property rect r: Overlay.ocrRect
    readonly property bool done: mine && Overlay.ocrState === "done"
    readonly property bool found: done && Overlay.ocrLineCount > 0
    readonly property color tint: "#6cc4ff"
    readonly property color dim: Qt.rgba(6 / 255, 8 / 255, 14 / 255, 0.55)

    Keys.onPressed: (e) => {
        if (e.key === Qt.Key_Escape) {
            Overlay.escape()
            e.accepted = true
        }
    }

    // Dim everything outside the region.
    Item {
        anchors.fill: parent
        readonly property bool none: !mode.mine || mode.r.width <= 0
        Rectangle { color: mode.dim; width: parent.width; height: parent.none ? parent.height : mode.r.y }
        Rectangle { visible: !parent.none; color: mode.dim; y: mode.r.y + mode.r.height; width: parent.width; height: parent.height - y }
        Rectangle { visible: !parent.none; color: mode.dim; y: mode.r.y; width: mode.r.x; height: mode.r.height }
        Rectangle { visible: !parent.none; color: mode.dim; x: mode.r.x + mode.r.width; y: mode.r.y; width: parent.width - x; height: mode.r.height }
    }

    MouseArea {
        anchors.fill: parent
        hoverEnabled: true
        acceptedButtons: Qt.LeftButton
        cursorShape: Qt.CrossCursor
        onPositionChanged: (m) => Overlay.pointerMoved(mode.screenIndex, m.x, m.y, false)
        onPressed: (m) => {
            mode.forceActiveFocus()
            Overlay.pointerPressed(mode.screenIndex, m.x, m.y)
        }
        onReleased: (m) => Overlay.pointerReleased(mode.screenIndex, m.x, m.y)
    }

    // Each recognised line.
    Repeater {
        model: mode.done ? Overlay.ocrBoxes : []
        delegate: Rectangle {
            required property rect modelData
            x: modelData.x - 3
            y: modelData.y - 1
            width: modelData.width + 6
            height: modelData.height + 2
            radius: 3
            color: Qt.rgba(108 / 255, 196 / 255, 1, 0.18)
            border.color: Qt.rgba(108 / 255, 196 / 255, 1, 0.75)
        }
    }

    // Scan: a soft bar sweeping down while Tesseract reads.
    Item {
        visible: mode.mine && Overlay.ocrState === "scanning"
        x: mode.r.x
        y: mode.r.y
        width: mode.r.width
        height: mode.r.height
        clip: true
        property real progress: 0
        NumberAnimation on progress {
            running: parent.visible
            from: 0
            to: 1
            duration: 650
            loops: Animation.Infinite
        }
        Rectangle {
            width: parent.width
            height: 40
            y: parent.height * parent.progress - height
            gradient: Gradient {
                GradientStop { position: 0; color: Qt.rgba(108 / 255, 196 / 255, 1, 0) }
                GradientStop { position: 1; color: Qt.rgba(108 / 255, 196 / 255, 1, 0.35) }
            }
        }
        Rectangle {
            width: parent.width
            height: 2
            y: parent.height * parent.progress - 1
            color: mode.tint
        }
    }

    // Region outline and size.
    Rectangle {
        visible: mode.mine
        x: mode.r.x - 0.75
        y: mode.r.y - 0.75
        width: mode.r.width + 1.5
        height: mode.r.height + 1.5
        color: "transparent"
        border.color: mode.tint
        border.width: 1.5
    }
    SizeLabel {
        visible: mode.mine
        region: mode.r
        text: Overlay.ocrSizeLabel
    }

    // Results: next to the region, kept on screen.
    Rectangle {
        id: panel
        visible: mode.done
        readonly property real m: 14
        readonly property bool fitsRight: mode.r.x + mode.r.width + m + width <= mode.width - m
        readonly property bool fitsLeft: mode.r.x - m - width >= m
        readonly property bool below: !fitsRight && !fitsLeft
        x: fitsRight ? mode.r.x + mode.r.width + m
            : fitsLeft ? mode.r.x - width - m
            : Math.min(Math.max(m, mode.r.x), mode.width - width - m)
        y: Math.max(m, Math.min(below ? mode.r.y + mode.r.height + m : mode.r.y, mode.height - height - m))
        width: 340
        height: col.implicitHeight
        radius: Theme.radius
        color: Theme.panel
        border.color: Theme.line
        clip: true

        Column {
            id: col
            width: parent.width

            Item {
                width: parent.width
                height: 44
                Row {
                    anchors.left: parent.left
                    anchors.leftMargin: 14
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 8
                    Icon { name: "ocr"; size: 18; color: Theme.accent2; anchors.verticalCenter: parent.verticalCenter }
                    Text {
                        text: mode.found ? "Extracted text" : "No text found"
                        color: Theme.text
                        font.weight: Font.DemiBold
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    Text {
                        visible: mode.found
                        text: Overlay.ocrWords + (Overlay.ocrWords === 1 ? " word · " : " words · ")
                            + Overlay.ocrLineCount + (Overlay.ocrLineCount === 1 ? " line" : " lines")
                        color: Theme.muted
                        anchors.verticalCenter: parent.verticalCenter
                    }
                }
                Rectangle {
                    visible: mode.found
                    anchors.right: parent.right
                    anchors.rightMargin: 12
                    anchors.verticalCenter: parent.verticalCenter
                    width: langText.implicitWidth + 12
                    height: 18
                    radius: 5
                    color: Qt.rgba(1, 1, 1, 0.08)
                    Text { id: langText; anchors.centerIn: parent; text: Overlay.ocrLanguage; color: Theme.muted; font.pixelSize: 11 }
                }
                Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.line }
            }

            // The text, editable before copying.
            ScrollView {
                visible: mode.found
                width: parent.width
                height: 170
                TextArea {
                    id: textArea
                    padding: 12
                    leftPadding: 14
                    rightPadding: 14
                    color: Theme.text
                    selectionColor: Theme.accent
                    font.family: Theme.mono
                    font.pixelSize: 13
                    wrapMode: TextArea.Wrap
                    selectByMouse: true
                    background: null
                    Keys.onEscapePressed: Overlay.escape()
                }
            }
            Text {
                visible: mode.done && !mode.found
                width: parent.width
                padding: 22
                horizontalAlignment: Text.AlignHCenter
                wrapMode: Text.Wrap
                text: "Try a larger area, or one with readable text."
                color: Theme.muted
            }

            Rectangle { width: parent.width; height: 1; color: Theme.line }
            Item {
                width: parent.width
                height: 52
                Row {
                    anchors.left: parent.left
                    anchors.leftMargin: 12
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 8
                    Btn {
                        visible: mode.found
                        primary: true
                        iconName: "copy"
                        text: "Copy"
                        onClicked: Overlay.copyText(textArea.text, false)
                    }
                    Btn {
                        visible: mode.found
                        text: "Copy as one line"
                        onClicked: Overlay.copyText(textArea.text, true)
                    }
                }
                Btn {
                    anchors.right: parent.right
                    anchors.rightMargin: 12
                    anchors.verticalCenter: parent.verticalCenter
                    text: "New area"
                    onClicked: {
                        Overlay.ocrNewArea()
                        mode.forceActiveFocus()
                    }
                }
            }
        }
    }

    // A new result fills the (editable) text box.
    Connections {
        target: Overlay
        function onOcrTextChanged() { textArea.text = Overlay.ocrText }
    }

    HintBar {
        visible: Overlay.focusScreen === mode.screenIndex && !mode.done
        HintBar.Hint { icon: "ocr"; text: "Grab text"; strong: true }
        HintBar.Hint { text: "Drag over any text" }
        HintBar.Hint { key: "Esc"; text: "back" }
    }
}
