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

    width: cardWidth
    height: Math.max(1, toastArea.height + list.contentHeight)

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
                width: Math.min(parent.width, row.implicitWidth + 28)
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
            anchors.top: toastArea.bottom
            width: parent.width
            height: contentHeight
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
            displaced: Transition {
                NumberAnimation { property: "y"; duration: 200; easing.type: Easing.OutCubic }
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
}
