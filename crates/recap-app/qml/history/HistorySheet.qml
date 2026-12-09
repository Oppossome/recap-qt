import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Window
import Recap

// History (08): a bottom sheet of past captures over a lightly dimmed desktop. A full-screen
// layer surface (for the dim) with keyboard focus while open. Dragging a card out slides the
// sheet away and lets drops through to the apps underneath.
Window {
    id: win

    // The sheet is up (it slides up after showing and down before hiding).
    property bool up: false
    // A card is being dragged out.
    property bool dragOut: false
    property bool confirmingClear: false
    // How much of the sheet stays visible while a card is dragged out.
    readonly property int peek: 28

    objectName: "recap-history"
    title: "Recap History"
    flags: Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint | Qt.Tool
    color: "transparent"
    width: screen ? screen.width : 1280
    height: screen ? screen.height : 800
    // Hidden while an overlay is up (it would be in the frozen image).
    // Becomes a layer surface in onCompleted; it must not be shown before that, or it
    // stays an ordinary window that other windows can cover.
    property bool ready: false
    visible: ready && History.shown && Overlay.state === "idle"

    // Everything is inside `page` so a dev grab (dev/GrabScene.qml) can render it.
    readonly property Item page: page

    Component.onCompleted: {
        History.prepareWindow(objectName)
        ready = true
    }

    // Keyboard focus back on the sheet whenever the window gets the keyboard again.
    onActiveChanged: if (active && visible) page.forceActiveFocus()

    onVisibleChanged: {
        if (visible) {
            up = false
            confirmingClear = false
            History.setKeyboard(objectName, true)
            // Next frame, so the closed position is drawn first and the slide animates.
            Qt.callLater(() => win.up = true)
            page.forceActiveFocus()
        }
    }

    // The sheet's slide in and out. Hiding and taking the keyboard back wait for them.
    readonly property int slideInMs: 340
    readonly property int slideOutMs: 240

    function close() {
        if (!up && !visible) return
        up = false
        closeTimer.restart()
    }
    // X11 without a compositing manager: the dim would show black instead of the desktop, so
    // the window is cut down to the sheet (wherever it slides, it stays inside that rect),
    // the toast above it and the Clear history dialog. The toast's band is where it sits
    // over the open sheet, so the shape does not change on every frame of a slide.
    readonly property var shapeRects: {
        if (History.seeThrough || !visible) return []
        const out = [[sheet.x, sheet.y, sheet.width, sheet.height]]
        if (toast.visible) out.push([toast.x, sheet.y - toast.height - 12, toast.width, toast.height])
        if (confirmingClear) out.push([confirmBox.x, confirmBox.y, confirmBox.width, confirmBox.height])
        return out
    }
    onShapeRectsChanged: History.setShape(objectName, JSON.stringify(shapeRects))

    Timer { id: closeTimer; interval: win.slideOutMs + 20; onTriggered: History.hide() }

    // Drag-out: the sheet drops to a strip, the dim goes and input passes through to the
    // apps underneath, which may take the keyboard. When the drag ends the sheet slides back
    // in and then takes the keyboard again (refocus), so Esc and the like work right away.
    function setDragOut(on) {
        refocus.stop()
        dragOut = on
        History.setPassthrough(win.objectName, on)
        if (on) History.setKeyboard(win.objectName, false)
        else refocus.start()
    }
    Timer {
        id: refocus
        interval: win.slideInMs + 20
        onTriggered: {
            if (!win.visible || win.dragOut) return
            History.setKeyboard(win.objectName, true)
            win.requestActivate()
            page.forceActiveFocus()
        }
    }

    Item {
        id: page
        anchors.fill: parent
        focus: true

        Keys.onPressed: (e) => {
            if (e.key === Qt.Key_Escape) {
                if (win.confirmingClear) win.confirmingClear = false
                else win.close()
                e.accepted = true
            }
        }

        // Light dim, stronger near the bottom where the sheet comes from.
        Rectangle {
            id: scrim
            anchors.fill: parent
            opacity: win.up && !win.dragOut ? 1 : 0
            Behavior on opacity { NumberAnimation { duration: 250 } }
            gradient: Gradient {
                GradientStop { position: 0.0; color: Qt.rgba(4 / 255, 5 / 255, 8 / 255, 0.12) }
                GradientStop { position: 0.35; color: Qt.rgba(4 / 255, 5 / 255, 8 / 255, 0.12) }
                GradientStop { position: 1.0; color: Qt.rgba(4 / 255, 5 / 255, 8 / 255, 0.42) }
            }
            MouseArea {
                anchors.fill: parent
                enabled: scrim.opacity > 0
                onClicked: win.close()
            }
        }

        Rectangle {
            id: sheet
            width: Math.min(820, parent.width - 32)
            height: Math.min(520, parent.height * 0.62)
            // Pinned to the bottom edge; only the offset below it animates. (Animating an
            // absolute y would also animate the window growing to full screen on first show.)
            anchors.horizontalCenter: parent.horizontalCenter
            anchors.bottom: parent.bottom
            transform: Translate {
                id: slide
                // Up: in place. Dragging out: only the top strip with the handle stays on
                // screen. Closed: fully below the edge.
                y: win.up && !win.dragOut ? 0 : win.up ? sheet.height - win.peek : sheet.height + 24
                Behavior on y {
                    NumberAnimation {
                        duration: win.up && !win.dragOut ? win.slideInMs : win.slideOutMs
                        easing.type: win.up && !win.dragOut ? Easing.OutBack : Easing.InCubic
                        easing.overshoot: 0.6
                    }
                }
            }
            topLeftRadius: 16
            topRightRadius: 16
            color: Theme.panel
            border.color: Theme.line

            // Clicks on the sheet never reach the dim.
            MouseArea { anchors.fill: parent }

            // Grab handle.
            Rectangle {
                x: (parent.width - width) / 2
                y: 6
                width: 36; height: 4; radius: 2
                color: Qt.rgba(1, 1, 1, 0.18)
            }

            // Header: title, count, filter, close.
            Item {
                id: header
                width: parent.width
                height: 62
                Row {
                    anchors.left: parent.left
                    anchors.leftMargin: 18
                    anchors.verticalCenter: parent.verticalCenter
                    anchors.verticalCenterOffset: 4
                    spacing: 9
                    Icon { name: "clock"; size: 18; color: Theme.green; anchors.verticalCenter: parent.verticalCenter }
                    Text {
                        text: "History"
                        color: Theme.text
                        font.pixelSize: 15
                        font.weight: Font.Bold
                        anchors.verticalCenter: parent.verticalCenter
                    }
                    Text {
                        text: History.count + " / " + History.limit
                        color: Theme.dim
                        font.family: Theme.mono
                        font.pixelSize: 12
                        anchors.verticalCenter: parent.verticalCenter
                    }
                }
                Row {
                    anchors.right: parent.right
                    anchors.rightMargin: 14
                    anchors.verticalCenter: parent.verticalCenter
                    anchors.verticalCenterOffset: 4
                    spacing: 10
                    Rectangle {
                        anchors.verticalCenter: parent.verticalCenter
                        width: segRow.implicitWidth + 6
                        height: 30
                        radius: Theme.radiusSmall
                        color: Qt.rgba(1, 1, 1, 0.05)
                        Row {
                            id: segRow
                            anchors.centerIn: parent
                            spacing: 2
                            Repeater {
                                model: [{ f: "all", l: "All" }, { f: "shot", l: "Screenshots" },
                                        { f: "rec", l: "Recordings" }, { f: "gif", l: "GIFs" }]
                                delegate: AbstractButton {
                                    id: seg
                                    required property var modelData
                                    readonly property bool on: History.filter === modelData.f
                                    implicitWidth: segLabel.implicitWidth + 20
                                    implicitHeight: 24
                                    hoverEnabled: true
                                    focusPolicy: Qt.NoFocus
                                    onClicked: History.filter = modelData.f
                                    background: Rectangle {
                                        radius: 6
                                        color: seg.on ? Theme.panel3 : seg.hovered ? Theme.hover : "transparent"
                                    }
                                    contentItem: Text {
                                        id: segLabel
                                        text: seg.modelData.l
                                        color: seg.on ? Theme.text : Theme.muted
                                        font.pixelSize: 12
                                        horizontalAlignment: Text.AlignHCenter
                                        verticalAlignment: Text.AlignVCenter
                                    }
                                }
                            }
                        }
                    }
                    IconButton {
                        iconName: "x"
                        tip: "Close   Esc"
                        onClicked: win.close()
                    }
                }
                Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.line }
            }

            // Body: day headers and rows of three cards.
            ListView {
                id: list
                anchors.top: header.bottom
                anchors.bottom: footer.top
                x: 14
                width: parent.width - 28
                clip: true
                topMargin: 4
                bottomMargin: 18
                model: History
                boundsBehavior: Flickable.StopAtBounds
                ScrollBar.vertical: ScrollBar { policy: ScrollBar.AsNeeded }
                readonly property real cardWidth: (width - 2 * 12) / 3

                delegate: Item {
                    id: row
                    required property string rowKind
                    required property string title
                    required property var cards
                    width: list.width
                    height: rowKind === "header" ? 36 : cardRow.height + 12

                    Text {
                        visible: row.rowKind === "header"
                        x: 4
                        anchors.bottom: parent.bottom
                        anchors.bottomMargin: 8
                        text: row.title
                        color: Theme.dim
                        font.pixelSize: 11
                        font.weight: Font.DemiBold
                        font.letterSpacing: 0.66
                        font.capitalization: Font.AllUppercase
                    }

                    Row {
                        id: cardRow
                        visible: row.rowKind === "cards"
                        spacing: 12
                        Repeater {
                            model: row.rowKind === "cards" ? row.cards : []
                            delegate: CaptureCard {
                                required property var modelData
                                required property int index
                                // The last column opens the popover to the left.
                                popSide: index === 2 ? "left" : "right"
                                width: list.cardWidth
                                history: true
                                kind: modelData.kind
                                name: modelData.name
                                info: modelData.info
                                badge: modelData.badge
                                pinned: modelData.pinned
                                missing: modelData.missing
                                thumbSource: modelData.thumb
                                fileUrl: modelData.fileUrl
                                // The thumbnail doubles as the drag picture.
                                dragImage: modelData.thumb

                                onCopyRequested: History.copy(modelData.entryId)
                                onSaveRequested: History.save(modelData.entryId)
                                onOpenRequested: (action) => History.open(modelData.entryId, action)
                                onPinRequested: History.togglePin(modelData.entryId)
                                onDismissRequested: History.remove(modelData.entryId)
                                onFolderRequested: History.showInFolder(modelData.entryId)
                                onDragStarted: win.setDragOut(true)
                                onDragFinished: win.setDragOut(false)
                            }
                        }
                    }
                }

                Text {
                    visible: History.emptyText !== ""
                    anchors.centerIn: parent
                    width: parent.width - 40
                    horizontalAlignment: Text.AlignHCenter
                    wrapMode: Text.Wrap
                    text: History.emptyText
                    color: Theme.muted
                }
            }

            // Footer: the limit, Change, Clear history…
            Item {
                id: footer
                anchors.bottom: parent.bottom
                width: parent.width
                height: 50
                Rectangle { width: parent.width; height: 1; color: Theme.line }
                Row {
                    anchors.left: parent.left
                    anchors.leftMargin: 18
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: 10
                    Text {
                        text: "Keeps the last " + History.limit + " captures"
                            + (History.pinnedCount > 0 ? " · " + History.pinnedCount + " pinned, always kept." : ".")
                        color: Theme.dim
                        font.pixelSize: 12
                    }
                    Text {
                        text: "Change"
                        color: Theme.accent2
                        font.pixelSize: 12
                        font.underline: changeArea.containsMouse
                        MouseArea {
                            id: changeArea
                            anchors.fill: parent
                            hoverEnabled: true
                            cursorShape: Qt.PointingHandCursor
                            onClicked: History.changeLimit()
                        }
                    }
                }
                DangerButton {
                    anchors.right: parent.right
                    anchors.rightMargin: 14
                    anchors.verticalCenter: parent.verticalCenter
                    iconName: "trash"
                    text: "Clear history…"
                    enabled: History.count > 0
                    onClicked: win.confirmingClear = true
                }
            }
        }

        // Toasts sit above the sheet.
        Toast {
            id: toast
            y: sheet.y + slide.y - height - 12
        }

        // Clear history? (asks first)
        Rectangle {
            anchors.fill: parent
            visible: win.confirmingClear
            color: Qt.rgba(0, 0, 0, 0.5)
            MouseArea { anchors.fill: parent; onClicked: win.confirmingClear = false }
            Rectangle {
                id: confirmBox
                anchors.centerIn: parent
                width: 380
                height: modal.implicitHeight + 40
                radius: Theme.radius
                color: Theme.panelSolid
                border.color: Theme.line
                MouseArea { anchors.fill: parent }
                Column {
                    id: modal
                    x: 20; y: 20
                    width: parent.width - 40
                    spacing: 6
                    Text { text: "Clear history?"; color: Theme.text; font.pixelSize: 15; font.weight: Font.DemiBold }
                    Text {
                        width: parent.width
                        wrapMode: Text.Wrap
                        lineHeight: 1.3
                        color: Theme.muted
                        text: "Removes all " + History.count + " entries"
                            + (History.pinnedCount > 0 ? ", including pinned ones" : "")
                            + ". Saved files stay where they are; captures that were only copied are deleted."
                    }
                    Item { width: 1; height: 12 }
                    Row {
                        anchors.right: parent.right
                        spacing: 8
                        PlainButton { text: "Cancel"; onClicked: win.confirmingClear = false }
                        DangerButton {
                            text: "Clear history"
                            onClicked: {
                                win.confirmingClear = false
                                History.clear()
                            }
                        }
                    }
                }
            }
        }
    }

    Connections {
        target: History
        function onToast(text, icon, tone) {
            toast.say(text, icon, tone)
        }
    }
    // Conversions started from these cards.
    Connections {
        target: Gifs
        function onToast(text, icon, tone) {
            toast.say(text, icon, tone)
        }
    }

    component PlainButton: AbstractButton {
        id: pb
        implicitWidth: pbLabel.implicitWidth + 28
        implicitHeight: 32
        hoverEnabled: true
        focusPolicy: Qt.NoFocus
        background: Rectangle { radius: Theme.radiusSmall; color: pb.hovered ? Theme.hover2 : Theme.hover }
        contentItem: Text {
            id: pbLabel
            text: pb.text
            color: Theme.text
            font.pixelSize: 13
            horizontalAlignment: Text.AlignHCenter
            verticalAlignment: Text.AlignVCenter
        }
    }

    component DangerButton: AbstractButton {
        id: db
        property string iconName
        implicitWidth: dbRow.implicitWidth + 24
        implicitHeight: 32
        hoverEnabled: true
        focusPolicy: Qt.NoFocus
        opacity: enabled ? 1 : 0.4
        background: Rectangle {
            radius: Theme.radiusSmall
            color: Qt.rgba(1, 77 / 255, 94 / 255, db.hovered ? 0.26 : 0.16)
        }
        contentItem: Item {
            Row {
                id: dbRow
                anchors.centerIn: parent
                spacing: 6
                Icon { visible: db.iconName !== ""; name: db.iconName; size: 15; color: Theme.danger; anchors.verticalCenter: parent.verticalCenter }
                Text { text: db.text; color: Theme.danger; font.pixelSize: 13; anchors.verticalCenter: parent.verticalCenter }
            }
        }
    }
}
