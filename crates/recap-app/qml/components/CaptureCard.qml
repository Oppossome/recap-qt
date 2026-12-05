import QtQuick
import QtQuick.Controls.Basic
import Recap

// One capture card (`.cap` in shared.css), shared by Quick access (05) and History (08):
// thumbnail with type badge, hover overlay (Copy / Save, icon toolbar, drag hint), info
// line and an optional auto-dismiss bar. Dragging the thumbnail hands the file to another
// app.
Rectangle {
    id: card

    property int cardId: -1
    property string kind: "shot"        // shot | rec | gif
    property string name
    property string info
    property string badge: "PNG"
    property bool pinned: false
    // `file://` URL for drag-out; empty while the file is being written.
    property string fileUrl
    // `file://` URL of the picture shown while dragging; empty until it is written.
    property string dragImage
    // Auto-dismiss countdown in ms; 0 = none.
    property int lifeMs: 0

    readonly property bool hovered: hover.hovered
    readonly property bool dragging: dragHandler.active

    signal copyRequested()
    signal saveRequested()
    signal openRequested(string action)   // edit | trim | gif
    signal pinRequested()
    signal dismissRequested()
    signal expired()
    signal dragStarted()
    signal dragFinished()

    width: 300
    implicitHeight: column.implicitHeight + 12
    height: implicitHeight
    radius: Theme.radius
    color: Theme.panel
    border.color: Theme.line

    HoverHandler { id: hover }

    Column {
        id: column
        x: 6
        y: 6
        width: parent.width - 12

        Item {
            id: thumbBox
            width: parent.width
            height: width * 10 / 16

            Rectangle {
                anchors.fill: parent
                radius: 8
                color: "black"
            }
            CaptureThumb {
                id: thumb
                anchors.fill: parent
                cardId: card.cardId
                radius: 8
            }

            // Recording: play icon until hovered.
            Rectangle {
                visible: card.kind === "rec" && !card.hovered
                anchors.centerIn: parent
                width: 38; height: 38; radius: 19
                color: Qt.rgba(0, 0, 0, 0.55)
                Icon { anchors.centerIn: parent; anchors.horizontalCenterOffset: 1; name: "play"; size: 16; color: "white" }
            }

            // Hover overlay.
            Rectangle {
                anchors.fill: parent
                radius: 8
                color: Qt.rgba(8 / 255, 9 / 255, 13 / 255, 0.5)
                opacity: card.hovered && !card.dragging ? 1 : 0
                visible: opacity > 0
                Behavior on opacity { NumberAnimation { duration: 150 } }

                Row {
                    anchors.centerIn: parent
                    spacing: 8
                    PillButton {
                        iconName: "copy"
                        text: "Copy"
                        light: true
                        onClicked: card.copyRequested()
                    }
                    PillButton {
                        iconName: "save"
                        text: "Save"
                        onClicked: card.saveRequested()
                    }
                }

                // Icon toolbar, top-right.
                Rectangle {
                    anchors.top: parent.top
                    anchors.right: parent.right
                    anchors.margins: 6
                    width: tools.implicitWidth + 4
                    height: tools.implicitHeight + 4
                    radius: 9
                    color: Qt.rgba(10 / 255, 11 / 255, 15 / 255, 0.7)
                    Row {
                        id: tools
                        anchors.centerIn: parent
                        spacing: 2
                        ToolIcon {
                            visible: card.kind === "shot"
                            iconName: "edit"; tip: "Edit"
                            onClicked: card.openRequested("edit")
                        }
                        ToolIcon {
                            visible: card.kind !== "shot"
                            iconName: "scissors"; tip: "Trim"
                            onClicked: card.openRequested("trim")
                        }
                        ToolIcon {
                            visible: card.kind === "rec"
                            iconName: "gif"; tip: "To GIF"
                            onClicked: card.openRequested("gif")
                        }
                        ToolIcon {
                            iconName: "pin"; tip: card.pinned ? "Release (auto-dismiss again)" : "Keep (don't auto-dismiss)"
                            on: card.pinned
                            onClicked: card.pinRequested()
                        }
                        ToolIcon {
                            iconName: "x"; tip: "Dismiss"; danger: true
                            onClicked: card.dismissRequested()
                        }
                    }
                }

                Row {
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    anchors.margins: 8
                    spacing: 4
                    visible: card.fileUrl !== ""
                    Icon { name: "grip"; size: 12; color: Qt.rgba(1, 1, 1, 0.8); anchors.verticalCenter: parent.verticalCenter }
                    Text { text: "Drag to an app"; color: Qt.rgba(1, 1, 1, 0.8); font.pixelSize: 11 }
                }
            }

            // Type badge, bottom-left, always shown.
            Rectangle {
                anchors.left: parent.left
                anchors.bottom: parent.bottom
                anchors.margins: 8
                width: badgeRow.implicitWidth + 12
                height: 21
                radius: 6
                color: Qt.rgba(0, 0, 0, 0.65)
                Row {
                    id: badgeRow
                    anchors.centerIn: parent
                    spacing: 5
                    Icon {
                        anchors.verticalCenter: parent.verticalCenter
                        size: 13
                        name: card.kind === "shot" ? "image" : card.kind === "rec" ? "video" : "gif"
                        color: card.kind === "shot" ? Theme.accent2 : card.kind === "rec" ? "#ff7a87" : "#ffc65c"
                    }
                    Text {
                        anchors.verticalCenter: parent.verticalCenter
                        text: card.badge
                        color: Theme.text
                        font.pixelSize: 11
                        font.weight: Font.DemiBold
                    }
                }
            }

            // Drag-out: an automatic (platform) drag carrying the file's URL.
            DragHandler {
                id: dragHandler
                target: null
                enabled: card.fileUrl !== ""
                cursorShape: Qt.ClosedHandCursor
                onActiveChanged: active ? card.dragStarted() : card.dragFinished()
            }
            HoverHandler { cursorShape: card.fileUrl !== "" ? Qt.OpenHandCursor : Qt.ArrowCursor }
            Item {
                id: dragSource
                anchors.fill: parent
                Drag.active: dragHandler.active
                Drag.dragType: Drag.Automatic
                Drag.supportedActions: Qt.CopyAction
                Drag.proposedAction: Qt.CopyAction
                Drag.mimeData: ({ "text/uri-list": card.fileUrl + "\r\n" })
                Drag.hotSpot: Qt.point(40, 25)
                Drag.imageSource: card.dragImage
                Drag.imageSourceSize: Qt.size(128, 80)
            }
        }

        // Info line: name, then `W × H · size · time`.
        Row {
            width: parent.width
            topPadding: 8
            bottomPadding: 2
            leftPadding: 4
            rightPadding: 4
            spacing: 8
            Text {
                id: nameText
                width: parent.width - 8 - parent.spacing - meta.implicitWidth
                text: card.name
                color: Theme.text
                font.pixelSize: 12
                font.weight: Font.DemiBold
                elide: Text.ElideMiddle
            }
            Text {
                id: meta
                text: card.info
                color: Theme.dim
                font.pixelSize: 11
                anchors.baseline: nameText.baseline
            }
        }

        // Auto-dismiss bar: counts down, paused while hovered, dragged or pinned.
        Item {
            visible: card.lifeMs > 0
            width: parent.width
            height: visible ? 8 : 0
            Rectangle {
                x: 4; y: 6
                width: parent.width - 8
                height: 2
                radius: 1
                color: Qt.rgba(1, 1, 1, 0.08)
                Rectangle {
                    width: parent.width * life.value
                    height: parent.height
                    radius: 1
                    color: card.pinned ? Theme.dim : Theme.accent2
                }
            }
        }
    }

    QtObject {
        id: life
        property real value: 1
    }
    NumberAnimation {
        id: lifeAnim
        target: life
        property: "value"
        from: 1
        to: 0
        duration: card.lifeMs
        running: card.lifeMs > 0
        paused: running && (card.hovered || card.pinned || card.dragging)
        onFinished: if (life.value <= 0) card.expired()
    }

    // White (primary) or translucent pill in the hover overlay.
    component PillButton: AbstractButton {
        id: pill
        property string iconName
        property bool light: false
        implicitWidth: pillRow.implicitWidth + 28
        implicitHeight: 32
        hoverEnabled: true
        focusPolicy: Qt.NoFocus
        background: Rectangle {
            radius: 16
            color: pill.light ? "white" : Qt.rgba(1, 1, 1, 0.18)
            opacity: pill.hovered ? 0.92 : 1
        }
        contentItem: Item {
            Row {
                id: pillRow
                anchors.centerIn: parent
                spacing: 6
                Icon { name: pill.iconName; size: 15; color: pill.light ? "#111111" : "white"; anchors.verticalCenter: parent.verticalCenter }
                Text {
                    text: pill.text
                    color: pill.light ? "#111111" : "white"
                    font.pixelSize: 12
                    font.weight: Font.DemiBold
                    anchors.verticalCenter: parent.verticalCenter
                }
            }
        }
    }

    // 26 px icon button in the card toolbar.
    component ToolIcon: AbstractButton {
        id: ti
        property string iconName
        property string tip
        property bool on: false
        property bool danger: false
        implicitWidth: 26
        implicitHeight: 26
        hoverEnabled: true
        focusPolicy: Qt.NoFocus
        background: Rectangle {
            radius: 7
            color: ti.on ? Theme.accent
                : ti.hovered ? (ti.danger ? Qt.rgba(1, 77 / 255, 94 / 255, 0.25) : Qt.rgba(1, 1, 1, 0.14))
                : "transparent"
        }
        contentItem: Item {
            Icon {
                anchors.centerIn: parent
                name: ti.iconName
                size: 14
                color: ti.on ? "white" : ti.danger && ti.hovered ? "#ff8592" : Theme.text
            }
        }
        ToolTip.visible: hovered && tip.length > 0
        ToolTip.delay: 500
        ToolTip.text: tip
    }
}
