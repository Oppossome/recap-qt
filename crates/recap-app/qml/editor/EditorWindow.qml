import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Dialogs
import QtQuick.Shapes
import Recap

// Image editor (03): a normal app window with a top bar, the tool rail, the canvas and the
// Beautify panel. Each window has its own EditorSession (all of its state); any number can
// be open side by side. Created by Main.qml for a `Windows` open request.
ApplicationWindow {
    id: win

    required property int requestId
    // Everything is inside `page` so the dev grab (Main.qml) can render it.
    readonly property Item page: page
    // Closing was confirmed (or nothing was unsaved).
    property bool closeConfirmed: false
    property bool confirmingClose: false

    width: 1280
    height: 820
    minimumWidth: 900
    minimumHeight: 560
    visible: true
    title: (session.dirty ? "• " : "") + (session.name || "Recap Editor") + " — Recap Editor"
    color: Theme.bg
    font.family: Theme.sans
    font.pixelSize: Theme.fontSize

    Component.onCompleted: {
        Windows.editorOpened()
        session.loadRequest(requestId)
        page.forceActiveFocus()
    }

    onClosing: (close) => {
        if (session.dirty && !closeConfirmed) {
            close.accepted = false
            confirmingClose = true
            return
        }
        Windows.editorClosed()
        Qt.callLater(win.destroy)
    }

    // Done: what Enter does in Settings › Capture (copy, save or both), then the image
    // goes to Quick access and the window closes.
    function done() {
        if (session.done()) closeNow()
    }

    function closeNow() {
        closeConfirmed = true
        win.close()
    }

    // ----- small controls (shared.css) ------------------------------------------------------

    component Btn: AbstractButton {
        id: btn
        property string iconName
        property bool primary: false
        implicitWidth: btnRow.implicitWidth + 24
        implicitHeight: 32
        hoverEnabled: true
        focusPolicy: Qt.NoFocus
        opacity: enabled ? 1 : 0.4
        background: Rectangle {
            radius: Theme.radiusSmall
            color: btn.primary ? (btn.hovered ? Qt.lighter(Theme.accent, 1.1) : Theme.accent)
                : btn.hovered ? Theme.hover2 : Theme.hover
        }
        contentItem: Item {
            Row {
                id: btnRow
                anchors.centerIn: parent
                spacing: 7
                Icon { visible: btn.iconName !== ""; name: btn.iconName; size: 16; color: btn.primary ? "white" : Theme.text; anchors.verticalCenter: parent.verticalCenter }
                Text { text: btn.text; color: btn.primary ? "white" : Theme.text; font.weight: Font.Medium; anchors.verticalCenter: parent.verticalCenter }
            }
        }
    }



    // ----- body: rail, stage, Beautify ----------------------------------------------------------

    Item {
        id: page
        anchors.fill: parent
        focus: true
        Rectangle {
            id: topbar
            width: parent.width
            z: 3
            height: 52
            color: Theme.panelSolid
            Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.line }
    
            Row {
                anchors.left: parent.left
                anchors.leftMargin: 14
                anchors.verticalCenter: parent.verticalCenter
                spacing: 10
    
                // Brand: conic-gradient ring logo, "Recap Editor".
                Item {
                    width: 22; height: 22
                    anchors.verticalCenter: parent.verticalCenter
                    Shape {
                        anchors.fill: parent
                        ShapePath {
                            strokeColor: "transparent"
                            fillGradient: ConicalGradient {
                                centerX: 11; centerY: 11; angle: 210
                                GradientStop { position: 0.0; color: "#7c6cff" }
                                GradientStop { position: 0.2; color: "#ff6b9a" }
                                GradientStop { position: 0.4; color: "#ffb02e" }
                                GradientStop { position: 0.6; color: "#3ddc97" }
                                GradientStop { position: 0.8; color: "#3fa7ff" }
                                GradientStop { position: 1.0; color: "#7c6cff" }
                            }
                            PathRectangle { x: 0; y: 0; width: 22; height: 22; radius: 7 }
                        }
                    }
                    Rectangle { anchors.centerIn: parent; width: 10; height: 10; radius: 5; color: Theme.panelSolid }
                }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    text: "Recap <font color='" + Theme.muted + "'>Editor</font>"
                    textFormat: Text.RichText
                    color: Theme.text
                    font.pixelSize: 14
                    font.weight: Font.Bold
                }
                Rectangle { width: 1; height: 22; color: Theme.line2; anchors.verticalCenter: parent.verticalCenter }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    text: session.name
                    color: Theme.text
                    font.weight: Font.DemiBold
                    elide: Text.ElideMiddle
                    width: Math.min(implicitWidth, 360)
                }
                Text {
                    anchors.verticalCenter: parent.verticalCenter
                    text: session.imageSize
                    color: Theme.muted
                }
            }
    
            Row {
                anchors.right: parent.right
                anchors.rightMargin: 14
                anchors.verticalCenter: parent.verticalCenter
                spacing: 8
                IconButton { iconName: "gear"; tip: "Settings   Ctrl+,"; onClicked: session.openSettings() }
                Btn { iconName: "folder"; text: "Open…"; onClicked: openDialog.open() }
                Btn { iconName: "check"; text: "Done"; primary: true; enabled: session.hasImage; onClicked: win.done() }
            }
        }


        Keys.onPressed: (e) => {
            const ctrl = e.modifiers & Qt.ControlModifier
            const shift = e.modifiers & Qt.ShiftModifier
            const alt = e.modifiers & Qt.AltModifier
            if (win.confirmingClose) {
                if (e.key === Qt.Key_Escape) win.confirmingClose = false
            } else if (ctrl && e.key === Qt.Key_S) {
                session.save()
            } else if (ctrl && e.key === Qt.Key_C) {
                session.copy()
            } else if (ctrl && e.key === Qt.Key_V) {
                session.paste()
            } else if (ctrl && e.key === Qt.Key_O) {
                openDialog.open()
            } else if (ctrl && e.key === Qt.Key_W) {
                win.close()
            } else if (ctrl && e.key === Qt.Key_Comma) {
                session.openSettings()
            } else if (ctrl && e.key === Qt.Key_Z) {
                if (shift) session.redo(); else session.undo()
            } else if (ctrl && e.key === Qt.Key_Y) {
                session.redo()
            } else if ((e.key === Qt.Key_Return || e.key === Qt.Key_Enter) && session.cropping) {
                session.applyCrop()
            } else if ((e.key === Qt.Key_Return || e.key === Qt.Key_Enter) && session.hasImage) {
                win.done()
            } else if (e.key === Qt.Key_Escape) {
                rail.closePopover()
                session.escape()
            } else if ((e.key === Qt.Key_Delete || e.key === Qt.Key_Backspace) && session.shapeSelected) {
                session.deleteSelected()
            } else if (!ctrl && !alt && e.text.length === 1 && session.toolKey(e.text)) {
                rail.closePopover()
            } else {
                return
            }
            e.accepted = true
        }

        // Back to the window after typing, so shortcuts work again.
        Connections {
            target: session
            function onTextEditingChanged() { if (!session.textEditing) page.forceActiveFocus() }
        }

        Rectangle {
            id: railBox
            y: topbar.height
            width: 60
            height: parent.height - topbar.height
            color: Theme.panelSolid
            z: 2
            Rectangle { anchors.right: parent.right; width: 1; height: parent.height; color: Theme.line }
            AnnotationTools {
                id: rail
                target: session
                vertical: true
                withCrop: true
                popDirection: "right"
                anchors.horizontalCenter: parent.horizontalCenter
                y: 12
            }
        }

        Item {
            id: stage
            anchors.left: railBox.right
            anchors.right: side.left
            anchors.top: topbar.bottom
            anchors.bottom: parent.bottom
            clip: true

            // Dotted background.
            Rectangle { anchors.fill: parent; color: "#0b0c10" }
            Image {
                anchors.fill: parent
                fillMode: Image.Tile
                source: "data:image/svg+xml;utf8," + encodeURIComponent(
                    "<svg xmlns='http://www.w3.org/2000/svg' width='18' height='18'>"
                    + "<circle cx='1' cy='1' r='1' fill='white' fill-opacity='0.07'/></svg>")
            }

            EditorSession {
                id: session
                anchors.fill: parent
                onWidthChanged: relayout()
                onHeightChanged: relayout()
            }

            MouseArea {
                anchors.fill: parent
                hoverEnabled: true
                acceptedButtons: Qt.LeftButton
                cursorShape: session.cursorShape
                onPressed: (m) => {
                    rail.closePopover()
                    page.forceActiveFocus()
                    session.pointerPressed(m.x, m.y)
                }
                onPositionChanged: (m) => session.pointerMoved(m.x, m.y, (m.modifiers & Qt.ShiftModifier) !== 0, pressed)
                onReleased: (m) => session.pointerReleased(m.x, m.y)
            }

            TextEditor {
                target: session
                active: session.textEditing
            }

            // Crop: size, Cancel, Apply.
            Rectangle {
                visible: session.cropping
                anchors.horizontalCenter: parent.horizontalCenter
                y: 16
                width: cropRow.implicitWidth + 20
                height: 44
                radius: Theme.radius
                color: Theme.panel
                border.color: Theme.line
                Row {
                    id: cropRow
                    anchors.centerIn: parent
                    spacing: 10
                    Text { text: session.cropLabel; color: Theme.muted; font.family: Theme.mono; font.pixelSize: 12; anchors.verticalCenter: parent.verticalCenter }
                    Btn { text: "Cancel"; onClicked: session.cancelCrop() }
                    Btn { text: "Apply   Enter"; iconName: "check"; primary: true; onClicked: session.applyCrop() }
                }
            }

            Row {
                anchors.left: parent.left
                anchors.bottom: parent.bottom
                anchors.margins: 14
                anchors.bottomMargin: 12
                spacing: 12
                Text { text: session.zoom + "%"; color: Theme.dim; font.family: Theme.mono; font.pixelSize: 12 }
                Text { text: "Paste or drop an image to edit it"; color: Theme.dim; font.family: Theme.mono; font.pixelSize: 12 }
            }

            // Drop an image to open it.
            DropArea {
                id: drop
                anchors.fill: parent
                keys: ["text/uri-list"]
                onDropped: (d) => {
                    if (d.hasUrls && d.urls.length > 0) {
                        session.openFile(d.urls[0].toString())
                        d.acceptProposedAction()
                    }
                }
            }
            Rectangle {
                visible: drop.containsDrag
                anchors.fill: parent
                anchors.margins: 12
                radius: 16
                color: Qt.rgba(124 / 255, 108 / 255, 1, 0.08)
                border.color: Theme.accent
                border.width: 2
                Text { anchors.centerIn: parent; text: "Drop image to open"; color: Theme.text; font.weight: Font.DemiBold }
            }

            Toast { id: toast }
        }

        BeautifyPanel {
            id: side
            session: session
            anchors.right: parent.right
            width: 292
            anchors.top: topbar.bottom
            anchors.bottom: parent.bottom
        }

        // Unsaved changes: ask before closing.
        Rectangle {
            anchors.fill: parent
            visible: win.confirmingClose
            color: Qt.rgba(0, 0, 0, 0.5)
            z: 10
            MouseArea { anchors.fill: parent; onClicked: win.confirmingClose = false }
            Rectangle {
                anchors.centerIn: parent
                width: 400
                height: ask.implicitHeight + 40
                radius: Theme.radius
                color: Theme.panelSolid
                border.color: Theme.line
                MouseArea { anchors.fill: parent }
                Column {
                    id: ask
                    x: 20; y: 20
                    width: parent.width - 40
                    spacing: 6
                    Text { text: "Close without finishing?"; color: Theme.text; font.pixelSize: 15; font.weight: Font.DemiBold }
                    Text {
                        width: parent.width
                        wrapMode: Text.Wrap
                        color: Theme.muted
                        text: session.name + " has changes that are not copied or saved."
                    }
                    Item { width: 1; height: 12 }
                    Row {
                        anchors.right: parent.right
                        spacing: 8
                        Btn { text: "Discard"; onClicked: win.closeNow() }
                        Btn { text: "Cancel"; onClicked: win.confirmingClose = false }
                        Btn {
                            text: "Done"
                            primary: true
                            onClicked: win.done()
                        }
                    }
                }
            }
        }
    }

    FileDialog {
        id: openDialog
        title: "Open image"
        nameFilters: ["Images (*.png *.jpg *.jpeg *.webp *.bmp *.gif)", "All files (*)"]
        onAccepted: session.openFile(selectedFile.toString())
    }

    Connections {
        target: session
        function onToast(text, icon, tone) {
            toast.show(text, icon, tone === "error" ? Theme.red : tone === "info" ? Theme.amber : Theme.green)
        }
    }
}
