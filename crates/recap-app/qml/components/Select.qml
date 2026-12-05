import QtQuick
import QtQuick.Controls.Basic
import Recap

// A drop-down (`select` in 07-settings.html). `options`: [{ v, l }]; `current`: a value.
ComboBox {
    id: box
    property var options: []
    property var current
    // Shown when `current` is none of the options.
    property string placeholder
    signal picked(var v)

    model: options
    textRole: "l"
    valueRole: "v"
    currentIndex: {
        for (let i = 0; i < options.length; i++)
            if (options[i].v === current) return i
        return -1
    }
    onActivated: (i) => box.picked(options[i].v)

    implicitWidth: Math.max(160, Math.min(280, contentWidthHint + 40))
    implicitHeight: 30
    font.pixelSize: Theme.fontSize
    readonly property real contentWidthHint: {
        let w = 0
        for (const o of options) w = Math.max(w, metrics.advanceWidth(o.l))
        return w
    }
    FontMetrics { id: metrics; font: box.font }

    background: Rectangle {
        radius: 7
        color: Theme.panel2
        border.color: box.hovered ? Qt.rgba(1, 1, 1, 0.25) : Theme.line2
    }
    contentItem: Text {
        leftPadding: 9
        rightPadding: 24
        text: box.currentIndex < 0 ? box.placeholder : box.displayText
        color: box.currentIndex < 0 ? Theme.muted : Theme.text
        font: box.font
        elide: Text.ElideRight
        verticalAlignment: Text.AlignVCenter
    }
    indicator: Icon {
        x: box.width - width - 8
        y: (box.height - height) / 2
        name: "chevron"
        size: 14
        color: Theme.muted
    }
    delegate: ItemDelegate {
        required property var modelData
        required property int index
        width: box.popup.width
        height: 30
        highlighted: box.highlightedIndex === index
        contentItem: Text {
            text: modelData.l
            color: Theme.text
            font: box.font
            verticalAlignment: Text.AlignVCenter
        }
        background: Rectangle {
            radius: 6
            color: highlighted ? Theme.hover2 : "transparent"
        }
    }
    popup: Popup {
        y: box.height + 4
        width: Math.max(box.width, 200)
        padding: 4
        implicitHeight: Math.min(contentItem.implicitHeight + 8, 320)
        contentItem: ListView {
            clip: true
            implicitHeight: contentHeight
            model: box.popup.visible ? box.delegateModel : null
            currentIndex: box.highlightedIndex
        }
        background: Rectangle {
            radius: 9
            color: Theme.panel2
            border.color: Theme.line2
        }
    }
}
