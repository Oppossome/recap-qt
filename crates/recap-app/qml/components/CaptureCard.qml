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
    // Thumbnail from a PNG file (History); Quick access cards use `cardId`.
    property string thumbSource
    // History card: Show in folder, Remove (keeps the file), a pin mark when not hovered.
    property bool history: false
    // History: the file was moved or deleted.
    property bool missing: false
    // Auto-dismiss countdown in ms; 0 = none.
    property int lifeMs: 0

    readonly property bool hovered: hover.hovered
    // The Convert to GIF popover is open, and which side of the card it opens on.
    property bool gifOpen: false
    property string popSide: "right"
    // A GIF is being made from this recording (re-read on each progress tick: Gifs.generation).
    readonly property bool converting: fileUrl !== "" && Gifs.busy(fileUrl, Gifs.generation)
    // A drag-out is running.
    property bool dragging: false

    function beginDrag() {
        // Released before the event loop came round: a click, not a drag.
        if (dragHandler.active && !dragging)
            dragging = true
    }

    signal copyRequested()
    signal saveRequested()
    signal openRequested(string action)   // edit | trim | gif
    signal pinRequested()
    signal dismissRequested()        // Quick access: dismiss; History: remove
    signal folderRequested()
    signal expired()
    signal dragStarted()
    signal dragFinished()
    signal gifToggled(bool open)

    function setGifOpen(open) {
        if (open === gifOpen) return
        if (open) {
            Gifs.prepare(fileUrl)
            gifPop.reset()
        }
        gifOpen = open
        gifToggled(open)
    }

    width: 300
    implicitHeight: column.implicitHeight + 12
    height: implicitHeight
    radius: Theme.radius
    color: Theme.panel
    border.color: Theme.line
    // Above its neighbours while the popover is out.
    z: gifOpen ? 10 : 0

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
                source: card.thumbSource
                radius: 8
            }

            // Recordings play on hover (Settings › Quick access), GIFs always animate.
            Loader {
                anchors.fill: parent
                anchors.margins: 1
                active: card.kind === "rec" && card.hovered && !card.dragging && !card.missing
                    && !card.converting && card.fileUrl !== "" && Prefs.playOnHover
                source: Qt.resolvedUrl("HoverVideo.qml")
                onLoaded: item.source = card.fileUrl
            }
            AnimatedImage {
                anchors.fill: parent
                anchors.margins: 1
                visible: card.kind === "gif" && card.fileUrl !== "" && !card.missing
                    && status === AnimatedImage.Ready
                source: card.kind === "gif" && !card.missing ? card.fileUrl : ""
                fillMode: Image.PreserveAspectCrop
                asynchronous: true
                cache: false
            }

            // Recording: play icon until hovered.
            Rectangle {
                visible: card.kind === "rec" && !card.hovered && !card.missing && !card.converting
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
                opacity: card.hovered && !card.dragging && !card.missing && !card.converting ? 1 : 0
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
                            on: card.gifOpen
                            enabled: card.fileUrl !== ""
                            onClicked: card.setGifOpen(!card.gifOpen)
                        }
                        ToolIcon {
                            visible: card.history
                            iconName: "folder"; tip: "Show in folder"
                            onClicked: card.folderRequested()
                        }
                        ToolIcon {
                            iconName: "pin"
                            tip: card.history ? (card.pinned ? "Unpin" : "Pin: always keep")
                                : card.pinned ? "Release (auto-dismiss again)" : "Keep (don't auto-dismiss)"
                            on: card.pinned
                            onClicked: card.pinRequested()
                        }
                        ToolIcon {
                            iconName: card.history ? "trash" : "x"
                            tip: card.history ? "Remove from history (keeps the file)" : "Dismiss"
                            danger: true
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

            // History: pinned mark top-left (the toolbar shows the state while hovered).
            Rectangle {
                visible: card.history && card.pinned && !card.hovered
                x: 8; y: 8
                width: 22; height: 22; radius: 6
                color: Theme.accent
                Icon { anchors.centerIn: parent; name: "pin"; size: 13; color: "white" }
            }

            // History: the file is gone.
            Rectangle {
                visible: card.missing
                anchors.fill: parent
                radius: 8
                color: Qt.rgba(8 / 255, 9 / 255, 13 / 255, 0.8)
                Column {
                    anchors.centerIn: parent
                    width: parent.width - 16
                    spacing: 8
                    Icon { anchors.horizontalCenter: parent.horizontalCenter; name: "warn"; size: 18; color: Theme.amber }
                    Text {
                        width: parent.width
                        horizontalAlignment: Text.AlignHCenter
                        text: "File was moved or deleted"
                        color: Theme.muted
                        font.pixelSize: 12
                        wrapMode: Text.Wrap
                    }
                    AbstractButton {
                        id: removeMissing
                        anchors.horizontalCenter: parent.horizontalCenter
                        implicitWidth: removeLabel.implicitWidth + 24
                        implicitHeight: 28
                        hoverEnabled: true
                        focusPolicy: Qt.NoFocus
                        onClicked: card.dismissRequested()
                        background: Rectangle { radius: Theme.radiusSmall; color: removeMissing.hovered ? Theme.hover2 : Theme.hover }
                        contentItem: Text { id: removeLabel; text: "Remove"; color: Theme.text; font.pixelSize: 12; horizontalAlignment: Text.AlignHCenter; verticalAlignment: Text.AlignVCenter }
                    }
                }
            }

            // Converting to GIF: progress and Cancel over the thumbnail.
            Rectangle {
                visible: card.converting
                anchors.fill: parent
                radius: 8
                color: Qt.rgba(8 / 255, 9 / 255, 13 / 255, 0.78)
                readonly property real progress: Gifs.progress(card.fileUrl, Gifs.generation)
                // Clicks stop here, short of the hover overlay below.
                MouseArea { anchors.fill: parent }
                Column {
                    anchors.centerIn: parent
                    // Above centre, so Cancel clears the badge on a small History card.
                    anchors.verticalCenterOffset: -6
                    width: parent.width * 0.7
                    spacing: 10
                    Text {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: "Converting to GIF…"
                        color: Theme.text
                        font.weight: Font.DemiBold
                    }
                    Rectangle {
                        width: parent.width; height: 4; radius: 2
                        color: Qt.rgba(1, 1, 1, 0.12)
                        Rectangle {
                            width: parent.width * parent.parent.parent.progress
                            height: parent.height; radius: 2
                            color: Theme.gif
                        }
                    }
                    Text {
                        anchors.horizontalCenter: parent.horizontalCenter
                        text: Gifs.progressText(card.fileUrl, Gifs.generation)
                        color: Theme.muted
                        font.pixelSize: 11
                        font.weight: Font.Medium
                    }
                    Btn {
                        id: cancelGif
                        anchors.horizontalCenter: parent.horizontalCenter
                        implicitHeight: 28
                        text: "Cancel"
                        onClicked: Gifs.cancel(card.fileUrl)
                    }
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
                        color: card.kind === "shot" ? Theme.accent2 : card.kind === "rec" ? Theme.modes.record.tint : Theme.gif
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

            // Drag-out: a platform drag carrying the file's URL. The order matters on Wayland:
            // the drag must start while the pointer is still pressed over this surface, and
            // only then may the window change (History slides away and lets drops through).
            // So: the handler notices the gesture, the next event-loop turn starts the drag,
            // and `dragStarted` is emitted once it is running.
            DragHandler {
                id: dragHandler
                target: null
                // Not from Cancel: a slip while clicking it must not drag the recording out.
                enabled: card.fileUrl !== "" && !card.missing && !cancelGif.pressed
                cursorShape: Qt.ClosedHandCursor
                onActiveChanged: if (active) Qt.callLater(card.beginDrag)
            }
            HoverHandler { cursorShape: card.fileUrl !== "" ? Qt.OpenHandCursor : Qt.ArrowCursor }
            Item {
                id: dragSource
                anchors.fill: parent
                // Ends with the drag itself, not with the handler: the platform drag takes
                // over the pointer, which deactivates the handler straight away.
                Drag.active: card.dragging
                Drag.dragType: Drag.Automatic
                Drag.supportedActions: Qt.CopyAction
                Drag.proposedAction: Qt.CopyAction
                // CRLF built at run time: Qt 6.11's qmlcachegen writes a "\r" escape into its C++
                // as a raw carriage return, which does not compile (the Flatpak runtime).
                Drag.mimeData: ({ "text/uri-list": card.fileUrl + String.fromCharCode(13, 10) })
                Drag.hotSpot: Qt.point(40, 25)
                Drag.imageSource: card.dragImage
                Drag.imageSourceSize: Qt.size(128, 80)
                // Queued: on Wayland this runs inside the drag's own event loop, after the
                // compositor was asked to start it.
                Drag.onDragStarted: Qt.callLater(card.dragStarted)
                Drag.onDragFinished: (dropAction) => {
                    card.dragging = false
                    card.dragFinished()
                }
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
            // Room for both; the name keeps at least 40% and the details are shortened first.
            readonly property real avail: width - leftPadding - rightPadding - spacing
            Text {
                id: nameText
                width: Math.max(parent.avail * 0.4, parent.avail - meta.implicitWidth)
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
                width: Math.min(implicitWidth, parent.avail - nameText.width)
                elide: Text.ElideRight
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
                color: Theme.hover
                Rectangle {
                    width: parent.width * life.value
                    height: parent.height
                    radius: 1
                    color: card.pinned ? Theme.dim : Theme.accent2
                }
            }
        }
    }

    // Convert to GIF, beside the card (bottom-aligned).
    GifPopover {
        id: gifPop
        visible: card.gifOpen
        fileUrl: card.fileUrl
        x: card.popSide === "left" ? -width - 12 : card.width + 12
        y: card.height - height
        onCloseRequested: card.setGifOpen(false)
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
        paused: running && (card.hovered || card.pinned || card.dragging || card.gifOpen || card.converting)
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
                color: ti.on ? "white" : ti.danger && ti.hovered ? Theme.danger : Theme.text
            }
        }
        ToolTip.visible: hovered && tip.length > 0
        ToolTip.delay: 500
        ToolTip.text: tip
    }
}
