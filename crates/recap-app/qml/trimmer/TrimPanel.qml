import QtQuick
import QtQuick.Controls.Basic
import Recap

// The Trimmer's side panel (FEATURES › 06 › Trim panel, Export as): Start / End fields,
// Start here / End here, length; format and its options; audio tracks; the estimate and
// Export.
Rectangle {
    id: panel

    required property var session
    // Playhead, seconds (Start here / End here).
    property real cur: 0
    // A field has the keyboard: the window's shortcuts stand aside.
    readonly property bool typing: startField.field.activeFocus || endField.field.activeFocus

    signal exportRequested()
    signal doneTyping()

    color: Theme.panelSolid
    Rectangle { width: 1; height: parent.height; color: Theme.line }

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
        width: panel.width - 1
        x: 1
        Column {
            id: inner
            x: 18
            width: parent.width - 36
            topPadding: 16
            bottomPadding: 16
            spacing: 0
        }
        Rectangle { width: parent.width; height: 1; color: Theme.line }
    }

    // A time field (`.tfield`): typed values are parsed and clamped; anything else is
    // ignored and the field shows the range again.
    component TimeField: Column {
        id: tf
        property string label
        property real value
        property alias field: input
        signal entered(string text)
        width: (parent.width - 8) / 2
        spacing: 5
        Text { text: tf.label; color: Theme.muted; font.pixelSize: 11 }
        TextField {
            id: input
            width: parent.width
            height: 32
            text: panel.session.time(tf.value)
            color: Theme.text
            font.family: Theme.mono
            font.pixelSize: 13
            leftPadding: 10
            selectByMouse: true
            background: Rectangle {
                radius: Theme.radiusSmall
                color: Qt.rgba(1, 1, 1, 0.04)
                border.color: input.activeFocus ? Theme.accent : Theme.line2
            }
            onAccepted: { tf.entered(text); panel.doneTyping() }
            onActiveFocusChanged: if (!activeFocus) text = Qt.binding(() => panel.session.time(tf.value))
            Keys.onEscapePressed: panel.doneTyping()
        }
    }

    component Check: Item {
        id: ck
        property string icon
        property string text
        property bool checked
        signal toggled(bool c)
        width: parent.width
        height: 26
        Icon { name: ck.icon; size: 16; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
        Text { x: 26; text: ck.text; color: Theme.text; anchors.verticalCenter: parent.verticalCenter }
        Toggle {
            anchors.right: parent.right
            anchors.verticalCenter: parent.verticalCenter
            checked: ck.checked
            enabled: ck.enabled
            onToggled: (c) => ck.toggled(c)
        }
    }

    readonly property bool gif: session.format === "gif"

    Flickable {
        anchors.fill: parent
        contentHeight: content.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds

        Column {
            id: content
            width: panel.width

            Section {
                Label { text: "Trim" }
                Row {
                    width: parent.width
                    spacing: 8
                    TimeField {
                        id: startField
                        label: "Start"
                        value: panel.session.start
                        onEntered: (t) => panel.session.typeStart(t)
                    }
                    TimeField {
                        id: endField
                        label: "End"
                        value: panel.session.end
                        onEntered: (t) => panel.session.typeEnd(t)
                    }
                }
                Item { width: 1; height: 8 }
                Row {
                    width: parent.width
                    spacing: 8
                    Btn {
                        width: (parent.width - 8) / 2
                        iconName: "bracketL"; text: "Start here"; key: "I"
                        onClicked: panel.session.startHere(panel.cur)
                    }
                    Btn {
                        width: (parent.width - 8) / 2
                        iconName: "bracketR"; text: "End here"; key: "O"
                        onClicked: panel.session.endHere(panel.cur)
                    }
                }
                Item {
                    width: parent.width
                    height: 34
                    Text { anchors.bottom: parent.bottom; text: "Length"; color: Theme.muted }
                    Row {
                        anchors.right: parent.right
                        anchors.bottom: parent.bottom
                        spacing: 6
                        Text {
                            text: panel.session.time(panel.session.end - panel.session.start)
                            color: Theme.text
                            font.family: Theme.mono
                            font.pixelSize: 13
                            font.weight: Font.DemiBold
                        }
                        Text {
                            text: (panel.session.start, panel.session.end, panel.session.cutLabel())
                            color: Theme.muted
                            anchors.baseline: parent.children[0].baseline
                        }
                    }
                }
            }

            Section {
                Label { text: "Export as" }
                Seg {
                    width: parent.width
                    fill: true
                    options: [{ v: "mp4", l: "MP4" }, { v: "gif", l: "GIF" }, { v: "webm", l: "WebM" }]
                    current: panel.session.format
                    onPicked: (v) => panel.session.format = v
                }
                Item { width: 1; height: 12 }
                Item {
                    visible: !panel.gif
                    width: parent.width; height: 30
                    Text { text: "Quality"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                    Seg {
                        anchors.right: parent.right
                        options: [{ v: "original", l: "Original" }, { v: "high", l: "High" }, { v: "small", l: "Small" }]
                        current: panel.session.quality
                        onPicked: (v) => panel.session.quality = v
                    }
                }
                Column {
                    visible: panel.gif
                    width: parent.width
                    spacing: 8
                    Item {
                        width: parent.width; height: 30
                        Text { text: "Frame rate"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                        Seg {
                            anchors.right: parent.right
                            options: [{ v: 10, l: "10" }, { v: 15, l: "15" }, { v: 24, l: "24" }]
                            current: panel.session.gifFps
                            onPicked: (v) => panel.session.gifFps = v
                        }
                    }
                    Item {
                        width: parent.width; height: 30
                        Text { text: "Width"; color: Theme.muted; anchors.verticalCenter: parent.verticalCenter }
                        Seg {
                            anchors.right: parent.right
                            options: [{ v: 480, l: "480" }, { v: 640, l: "640" }, { v: 960, l: "960" }]
                            current: panel.session.gifWidth
                            onPicked: (v) => panel.session.gifWidth = v
                        }
                    }
                }
            }

            Section {
                Label { text: "Audio" }
                Column {
                    width: parent.width
                    spacing: 8
                    opacity: panel.gif ? 0.4 : 1
                    Check {
                        icon: "speaker"; text: "System audio"
                        enabled: !panel.gif && panel.session.hasSystem
                        checked: panel.session.keepSystem && panel.session.hasSystem
                        onToggled: (c) => panel.session.keepSystem = c
                    }
                    Check {
                        icon: "mic"; text: "Microphone"
                        enabled: !panel.gif && panel.session.hasMic
                        checked: panel.session.keepMic && panel.session.hasMic
                        onToggled: (c) => panel.session.keepMic = c
                    }
                }
                Text {
                    width: parent.width
                    topPadding: 8
                    wrapMode: Text.Wrap
                    text: panel.gif ? "GIFs have no audio."
                        : !panel.session.hasSystem && !panel.session.hasMic ? "This recording has no audio."
                        : "Unchecked tracks are removed from the export."
                    color: Theme.dim
                    font.pixelSize: 11
                }
            }

            Section {
                Item {
                    width: parent.width
                    height: 22
                    Text { anchors.baseline: est.baseline; text: "Estimated size"; color: Theme.muted }
                    Text {
                        id: est
                        anchors.right: parent.right
                        text: panel.session.estimate
                        color: Theme.text
                        font.family: Theme.mono
                        font.pixelSize: 15
                        font.weight: Font.DemiBold
                    }
                }
                Item { width: 1; height: 14 }
                Btn {
                    width: parent.width
                    height: 38
                    primary: true
                    iconName: "save"
                    text: "Export " + panel.session.format.toUpperCase().replace("WEBM", "WebM")
                    enabled: panel.session.loaded && panel.session.exportState !== "running"
                    onClicked: panel.exportRequested()
                }
            }
        }
    }
}
