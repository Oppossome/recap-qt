import QtQuick
import QtQuick.Window
import Recap

// Quick access (05): the stack of recent captures in a bottom corner of the screen. A
// layer-shell surface (see QuickAccess.prepareWindow) that only takes keyboard focus when
// clicked. Newest card at the bottom, nearest the corner.
Window {
    id: win

    readonly property int cardWidth: 300
    readonly property bool right: QuickAccess.right

    objectName: "recap-quick-access"
    title: "Recap Quick access"
    flags: Qt.FramelessWindowHint | Qt.WindowStaysOnTopHint | Qt.Tool
    color: "transparent"
    screen: Qt.application.screens[Math.min(QuickAccess.screen, Qt.application.screens.length - 1)]
    // Hidden while an overlay is up (it would be in the frozen image).
    // Becomes a layer surface in onCompleted; must not be shown before that.
    property bool ready: false
    visible: ready && QuickAccess.count > 0 && Overlay.state === "idle"

    // Cards with the Convert to GIF popover out: the window widens (and grows a little
    // taller) to fit it beside the card.
    property int gifOpen: 0
    readonly property int popRoom: gifOpen > 0 ? 262 : 0

    width: cardWidth + popRoom
    height: Math.max(1, toastArea.height + list.contentHeight + (gifOpen > 0 ? 60 : 0))

    // Everything is inside `page` so the dev grab (Main.qml) can render it.
    readonly property Item page: page

    Component.onCompleted: {
        QuickAccess.prepareWindow(objectName)
        ready = true
    }
    onRightChanged: QuickAccess.prepareWindow(objectName)

    // "Time ago" in the info lines.
    Timer {
        interval: 20000
        repeat: true
        running: win.visible
        onTriggered: QuickAccess.tick()
    }

    Item {
        id: page
        anchors.fill: parent

        // Toasts sit above the stack, inside the window.
        Item {
            id: toastArea
            width: parent.width
            height: toast.opacity > 0 ? toast.height + 10 : 0

            Rectangle {
                id: toast
                property string icon: "check"
                property color iconColor: Theme.green

                function show(text, icon, color) {
                    label.text = text
                    toast.icon = icon || "check"
                    toast.iconColor = color || Theme.green
                    toast.opacity = 1
                    hideTimer.restart()
                }

                x: win.right ? parent.width - width : 0
                width: Math.min(win.cardWidth, row.implicitWidth + 28)
                height: 38
                radius: 10
                color: Theme.panel
                border.color: Theme.line2
                opacity: 0
                visible: opacity > 0
                Behavior on opacity { NumberAnimation { duration: 160 } }

                Row {
                    id: row
                    anchors.centerIn: parent
                    spacing: 9
                    Icon { name: toast.icon; color: toast.iconColor; size: 16; anchors.verticalCenter: parent.verticalCenter }
                    Text {
                        id: label
                        width: Math.min(implicitWidth, win.cardWidth - 28 - 25)
                        elide: Text.ElideMiddle
                        color: Theme.text
                        font.pixelSize: Theme.fontSize
                        anchors.verticalCenter: parent.verticalCenter
                    }
                }
                Timer { id: hideTimer; interval: Theme.toastMs; onTriggered: toast.opacity = 0 }
            }
        }

        ListView {
            id: list
            anchors.bottom: parent.bottom
            x: win.right ? win.popRoom : 0
            width: win.cardWidth
            height: contentHeight
            // Row 0 (the newest) is at the bottom, nearest the corner. Laid out from the
            // bottom, a card leaving moves only the ones above it, down into its place.
            verticalLayoutDirection: ListView.BottomToTop
            interactive: false
            spacing: 10
            model: QuickAccess

            add: Transition {
                NumberAnimation {
                    property: "x"
                    from: win.right ? win.cardWidth * 1.2 : -win.cardWidth * 1.2
                    to: 0
                    duration: 350
                    easing.type: Easing.OutBack
                    easing.overshoot: 1.2
                }
                NumberAnimation { property: "opacity"; from: 0; to: 1; duration: 250 }
            }
            // A card pushed up by a newer one may still be sliding in: finish that too, or
            // it stays half-faded.
            displaced: Transition {
                NumberAnimation { property: "y"; duration: 200; easing.type: Easing.OutCubic }
                // (A card on its way out keeps going.)
                NumberAnimation {
                    property: "opacity"; duration: 200
                    to: ViewTransition.item && ViewTransition.item.leaving ? 0 : 1
                }
                NumberAnimation {
                    property: "x"; duration: 200; easing.type: Easing.OutCubic
                    to: ViewTransition.item && ViewTransition.item.leaving
                        ? (win.right ? win.cardWidth * 1.2 : -win.cardWidth * 1.2) : 0
                }
            }

            delegate: CaptureCard {
                id: card
                required cardId
                required kind
                required name
                required info
                required badge
                required pinned
                required property bool hasFile
                required dragImage

                property bool leaving: false

                width: win.cardWidth
                // Re-read when the file appears (written in the background).
                fileUrl: hasFile ? QuickAccess.fileUrl(cardId) : ""
                lifeMs: QuickAccess.autoDismissMs
                popSide: win.right ? "left" : "right"
                onGifToggled: (open) => win.gifOpen += open ? 1 : -1
                Component.onDestruction: if (gifOpen) win.gifOpen -= 1

                function leave() {
                    if (leaving) return
                    leaving = true
                    leaveAnim.start()
                }

                onCopyRequested: QuickAccess.copy(cardId)
                onSaveRequested: QuickAccess.save(cardId)
                onOpenRequested: (action) => QuickAccess.open(cardId, action)
                onPinRequested: QuickAccess.togglePin(cardId)
                onDismissRequested: leave()
                onExpired: leave()

                SequentialAnimation {
                    id: leaveAnim
                    ParallelAnimation {
                        NumberAnimation {
                            target: card; property: "x"
                            to: win.right ? win.cardWidth * 1.2 : -win.cardWidth * 1.2
                            duration: 280; easing.type: Easing.InCubic
                        }
                        NumberAnimation { target: card; property: "opacity"; to: 0; duration: 280 }
                    }
                    ScriptAction { script: QuickAccess.dismiss(card.cardId) }
                }
            }
        }
    }

    Connections {
        target: QuickAccess
        function onToast(text, icon, tone) {
            toast.show(text, icon, tone === "error" ? Theme.red : tone === "info" ? Theme.amber : Theme.green)
        }
    }
    // Conversions started from these cards.
    Connections {
        target: Gifs
        function onToast(text, icon, tone) {
            toast.show(text, icon, tone === "error" ? Theme.red : tone === "info" ? Theme.amber : Theme.green)
        }
    }
}
