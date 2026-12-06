import QtQuick
import QtQuick.Controls.Basic
import Recap

// A text button with an optional icon (`.btn` in shared.css); `primary` is the accent one.
AbstractButton {
    id: btn
    property string iconName
    property bool primary: false
    // Destructive (`.btn.danger`): red text on a red wash.
    property bool danger: false
    // Shown as a key hint after the text, e.g. "Esc".
    property string key

    implicitWidth: btnRow.implicitWidth + 24
    implicitHeight: 32
    hoverEnabled: true
    focusPolicy: Qt.NoFocus
    opacity: enabled ? 1 : 0.4

    background: Rectangle {
        radius: Theme.radiusSmall
        color: btn.primary ? (btn.hovered ? Qt.lighter(Theme.accent, 1.1) : Theme.accent)
            : btn.danger ? Qt.rgba(1, 77 / 255, 94 / 255, btn.hovered ? 0.24 : 0.15)
            : btn.hovered ? Theme.hover2 : Theme.hover
    }
    contentItem: Item {
        Row {
            id: btnRow
            anchors.centerIn: parent
            spacing: 7
            Icon {
                visible: btn.iconName !== ""
                name: btn.iconName
                size: 16
                color: btn.primary ? "white" : btn.danger ? Theme.danger : Theme.text
                anchors.verticalCenter: parent.verticalCenter
            }
            Text {
                text: btn.text
                color: btn.primary ? "white" : btn.danger ? Theme.danger : Theme.text
                font.weight: Font.Medium
                anchors.verticalCenter: parent.verticalCenter
            }
            Kbd {
                visible: btn.key !== ""
                text: btn.key
                anchors.verticalCenter: parent.verticalCenter
            }
        }
    }
}
