import QtQuick
import QtQuick.Controls.Basic
import Recap

// Square icon button (.ibtn in shared.css) with a tooltip.
AbstractButton {
    id: root
    property string iconName: ""
    property string tip: ""
    property color iconColor: Theme.text
    property bool active: false
    property int iconSize: 18

    implicitWidth: 34
    implicitHeight: 34
    hoverEnabled: true
    focusPolicy: Qt.NoFocus

    background: Rectangle {
        radius: Theme.radiusSmall
        color: root.active ? Theme.accent : root.hovered && root.enabled ? Theme.hover : "transparent"
        Behavior on color { ColorAnimation { duration: Theme.fast } }
    }

    contentItem: Item {
        Icon {
            anchors.centerIn: parent
            name: root.iconName
            size: root.iconSize
            color: root.active ? "white" : root.iconColor
            opacity: root.enabled ? 1 : 0.35
        }
    }

    ToolTip.visible: hovered && tip.length > 0
    ToolTip.delay: 500
    ToolTip.text: tip
}
