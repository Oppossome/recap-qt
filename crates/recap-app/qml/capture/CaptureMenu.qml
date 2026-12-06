import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts
import Recap

// The Capture menu panel (FEATURES › 01): four mode cards and one footer row.
// Keyboard: 1–4, ←/→/Tab, Enter, S/M audio, H history, Ctrl+, settings, Esc cancel.
Rectangle {
    id: root

    signal startMode(string mode)
    signal cancelled()
    signal historyRequested()
    signal settingsRequested()

    property int selected: 0
    readonly property var modes: [
        { id: "screenshot", icon: "screenshot", name: "Screenshot", desc: "Region, window or full screen" },
        { id: "record", icon: "video", name: "Record", desc: "Video of an area, with audio" },
        { id: "ocr", icon: "ocr", name: "Grab text", desc: "OCR any text on screen" },
        { id: "colour", icon: "pipette", name: "Pick colour",
          desc: "Magnifier, copies " + AppSettings.colourFormat.toUpperCase() }
    ]
    readonly property bool recordSelected: modes[selected].id === "record"

    width: 560
    implicitHeight: column.implicitHeight + 24
    radius: Theme.radius
    color: Theme.panel
    border.color: Theme.line
    focus: true

    function select(i) { selected = (i + modes.length) % modes.length }

    Keys.onPressed: (e) => {
        const ctrl = e.modifiers & Qt.ControlModifier
        if (e.key >= Qt.Key_1 && e.key <= Qt.Key_4 && !ctrl) {
            select(e.key - Qt.Key_1); startMode(modes[selected].id)
        } else if (e.key === Qt.Key_Right || e.key === Qt.Key_Tab) {
            select(selected + 1)
        } else if (e.key === Qt.Key_Left || e.key === Qt.Key_Backtab) {
            select(selected - 1)
        } else if (e.key === Qt.Key_Return || e.key === Qt.Key_Enter) {
            startMode(modes[selected].id)
        } else if (e.key === Qt.Key_S && !ctrl) {
            AppSettings.systemAudio = !AppSettings.systemAudio
        } else if (e.key === Qt.Key_M && !ctrl) {
            AppSettings.microphone = !AppSettings.microphone
        } else if (e.key === Qt.Key_H && !ctrl) {
            historyRequested()
        } else if (e.key === Qt.Key_Comma && ctrl) {
            settingsRequested()
        } else if (e.key === Qt.Key_Escape) {
            cancelled()
        } else {
            return
        }
        e.accepted = true
    }

    ColumnLayout {
        id: column
        anchors.fill: parent
        anchors.margins: 12
        spacing: 10

        RowLayout {
            spacing: 8
            Repeater {
                model: root.modes
                delegate: Rectangle {
                    id: card
                    required property var modelData
                    required property int index
                    readonly property var tint: Theme.modes[modelData.id]
                    readonly property bool isSelected: root.selected === index

                    Layout.fillWidth: true
                    Layout.preferredWidth: 1
                    implicitHeight: cardCol.implicitHeight + 32
                    radius: Theme.radius
                    color: isSelected || mouse.containsMouse ? Qt.rgba(1, 1, 1, 0.07) : Qt.rgba(1, 1, 1, 0.03)
                    border.color: isSelected ? tint.tint : "transparent"

                    // Soft 3px ring outside the selected card.
                    Rectangle {
                        anchors.fill: parent
                        anchors.margins: -3
                        radius: parent.radius + 3
                        color: "transparent"
                        border.width: 3
                        border.color: card.tint.bg
                        visible: card.isSelected
                    }

                    ColumnLayout {
                        id: cardCol
                        anchors.horizontalCenter: parent.horizontalCenter
                        anchors.top: parent.top
                        anchors.topMargin: 18
                        width: parent.width - 16
                        spacing: 8

                        Rectangle {
                            Layout.alignment: Qt.AlignHCenter
                            width: 44; height: 44; radius: 12
                            color: card.tint.bg
                            Icon { anchors.centerIn: parent; name: card.modelData.icon; size: 24; color: card.tint.tint }
                        }
                        Text {
                            Layout.alignment: Qt.AlignHCenter
                            text: card.modelData.name
                            color: Theme.text
                            font.pixelSize: 13
                            font.weight: Font.DemiBold
                        }
                        Text {
                            Layout.fillWidth: true
                            Layout.topMargin: -4
                            text: card.modelData.desc
                            color: Theme.muted
                            font.pixelSize: Theme.fontSmall
                            horizontalAlignment: Text.AlignHCenter
                            wrapMode: Text.WordWrap
                        }
                    }

                    Kbd { anchors.top: parent.top; anchors.right: parent.right; anchors.margins: 8; text: String(card.index + 1); opacity: 0.7 }

                    MouseArea {
                        id: mouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onEntered: root.selected = card.index
                        onClicked: root.startMode(card.modelData.id)
                    }
                }
            }
        }

        // Footer
        RowLayout {
            Layout.leftMargin: 2
            Layout.rightMargin: 2
            spacing: 4

            Rectangle {
                implicitWidth: audioRow.implicitWidth + 10
                implicitHeight: 28
                radius: 8
                color: root.recordSelected ? Qt.rgba(1, 77 / 255, 94 / 255, 0.08) : "transparent"
                Behavior on color { ColorAnimation { duration: Theme.fast } }

                RowLayout {
                    id: audioRow
                    anchors.verticalCenter: parent.verticalCenter
                    x: 8
                    spacing: 4
                    Text {
                        text: "Audio"
                        color: root.recordSelected ? Theme.danger : Theme.dim
                        font.pixelSize: 12
                        Layout.rightMargin: 4
                    }
                    AudioToggle {
                        on: AppSettings.systemAudio
                        iconOn: "speaker"; iconOff: "speakerOff"
                        tip: "System audio: " + (on ? "on" : "off") + "   S"
                        onClicked: AppSettings.systemAudio = !AppSettings.systemAudio
                    }
                    AudioToggle {
                        on: AppSettings.microphone
                        iconOn: "mic"; iconOff: "micOff"
                        tip: "Microphone: " + (on ? "on" : "off") + "   M"
                        onClicked: AppSettings.microphone = !AppSettings.microphone
                    }
                }
            }

            Item { Layout.fillWidth: true }

            Row {
                spacing: 5
                Layout.rightMargin: 6
                Kbd { text: "Esc"; anchors.verticalCenter: parent.verticalCenter }
                Text { text: "cancel"; color: Theme.dim; font.pixelSize: 12; anchors.verticalCenter: parent.verticalCenter }
            }
            IconButton {
                implicitWidth: 28; implicitHeight: 28; iconSize: 15
                iconName: "clock"; iconColor: hovered ? Theme.text : Theme.dim
                tip: "History   H"
                onClicked: root.historyRequested()
            }
            IconButton {
                implicitWidth: 28; implicitHeight: 28; iconSize: 15
                iconName: "gear"; iconColor: hovered ? Theme.text : Theme.dim
                tip: "Settings   Ctrl+,"
                onClicked: root.settingsRequested()
            }
        }
    }

    component AudioToggle: AbstractButton {
        id: toggle
        property bool on: false
        property string iconOn
        property string iconOff
        property string tip

        implicitWidth: 28
        implicitHeight: 24
        hoverEnabled: true
        focusPolicy: Qt.NoFocus
        background: Rectangle {
            radius: 6
            color: toggle.on ? Qt.rgba(61 / 255, 220 / 255, 151 / 255, 0.16) : Qt.rgba(1, 1, 1, 0.06)
        }
        contentItem: Item {
            Icon {
                anchors.centerIn: parent
                size: 15
                name: toggle.on ? toggle.iconOn : toggle.iconOff
                color: toggle.on ? Theme.green : toggle.hovered ? Theme.text : Theme.dim
            }
        }
        ToolTip.visible: hovered
        ToolTip.delay: 400
        ToolTip.text: tip
    }
}
