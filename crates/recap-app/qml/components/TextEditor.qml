import QtQuick
import QtQuick.Shapes
import Recap

// The box for typing a text annotation (`textarea.annot-text`): `Enter` confirms,
// `Shift+Enter` adds a line, `Esc` cancels. Rust draws the text once it is committed.
Item {
    id: root

    // `target` has textPos, textFontPx, textColour and setDraftText(), commitText(),
    // cancelText(): the Overlay singleton or an EditorSession.
    required property var target
    // Show the editor (target.textEditing, on this screen).
    property bool active: false

    readonly property real fs: Math.max(1, root.target.textFontPx)

    visible: active
    x: root.target.textPos.x
    y: root.target.textPos.y
    width: Math.max(40, edit.contentWidth + 4 + fs * 0.6)
    height: Math.max(fs * 1.2, edit.contentHeight)

    onActiveChanged: {
        if (active) {
            edit.text = ""
            edit.forceActiveFocus()
        }
    }

    Rectangle {
        anchors.fill: parent
        color: Qt.rgba(0, 0, 0, 0.15)
    }
    // Dashed outline, 3 px out.
    Shape {
        x: -3; y: -3
        width: root.width + 6
        height: root.height + 6
        ShapePath {
            strokeColor: Theme.accent2
            strokeWidth: 1.5
            fillColor: "transparent"
            strokeStyle: ShapePath.DashLine
            dashPattern: [3, 2]
            startX: 0; startY: 0
            PathLine { x: root.width + 6; y: 0 }
            PathLine { x: root.width + 6; y: root.height + 6 }
            PathLine { x: 0; y: root.height + 6 }
            PathLine { x: 0; y: 0 }
        }
    }

    TextEdit {
        id: edit
        anchors.fill: parent
        leftPadding: 2
        topPadding: root.fs * 0.08
        color: root.target.textColour
        font.family: Theme.sans
        font.pixelSize: root.fs
        font.weight: Font.DemiBold
        textFormat: TextEdit.PlainText
        wrapMode: TextEdit.NoWrap
        selectByMouse: true
        cursorDelegate: Rectangle { width: 2; color: edit.color }

        onTextChanged: if (root.active) root.target.setDraftText(text)

        Keys.onPressed: (e) => {
            if (e.key === Qt.Key_Escape) {
                root.target.cancelText()
                e.accepted = true
            } else if ((e.key === Qt.Key_Return || e.key === Qt.Key_Enter)
                       && !(e.modifiers & Qt.ShiftModifier)) {
                root.target.setDraftText(text)
                root.target.commitText()
                e.accepted = true
            }
        }
    }
}
