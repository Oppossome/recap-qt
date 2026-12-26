import QtQuick
import QtQuick.Shapes
import Recap

// Capture & annotate (02) on one screen: region select, then the edit phase with handles
// and the toolbar. All state lives in the Overlay singleton; this only draws it and
// forwards input. Coordinates here are logical pixels of this screen.
Item {
    id: tool

    property int screenIndex: 0

    readonly property bool hasSelection: Overlay.activeScreen === screenIndex
    readonly property bool editing: hasSelection && Overlay.phase === "edit"
    readonly property bool pointerHere: Overlay.pointerScreen === screenIndex
    readonly property bool hovering: pointerHere && Overlay.hoverLabel !== ""
    readonly property rect sel: Overlay.selection
    // The undimmed hole: the selection, else the window a click would snap to.
    readonly property rect hole: hasSelection ? sel : hovering ? Overlay.hoverRect : Qt.rect(0, 0, 0, 0)
    readonly property color dim: Theme.overlayDim(editing ? 0.55 : 0.5)
    readonly property color outline: Theme.accent2

    // Back to the tool after typing, so shortcuts work again.
    readonly property bool typing: editing && Overlay.textEditing
    onTypingChanged: if (!typing && visible) forceActiveFocus()

    Keys.onPressed: (e) => {
        const ctrl = e.modifiers & Qt.ControlModifier
        const shift = e.modifiers & Qt.ShiftModifier
        const alt = e.modifiers & Qt.AltModifier
        if (e.key === Qt.Key_Escape) {
            bar.closePopover()
            Overlay.escape()
        } else if (e.key === Qt.Key_Space && Overlay.activeScreen < 0) {
            Overlay.selectFull(Overlay.pointerScreen >= 0 ? Overlay.pointerScreen : screenIndex)
        } else if (!editing) {
            return
        } else if ((e.key === Qt.Key_Delete || e.key === Qt.Key_Backspace) && Overlay.shapeSelected) {
            Overlay.deleteSelected()
        } else if (ctrl && e.key === Qt.Key_Z) {
            if (shift) Overlay.redo(); else Overlay.undo()
        } else if (ctrl && e.key === Qt.Key_Y) {
            Overlay.redo()
        } else if (e.key === Qt.Key_Return || e.key === Qt.Key_Enter) {
            Overlay.confirm()
        } else if (ctrl && e.key === Qt.Key_C) {
            Overlay.copy()
        } else if (ctrl && e.key === Qt.Key_S) {
            Overlay.save()
        } else if (ctrl && e.key === Qt.Key_E) {
            Overlay.openEditor()
        } else if (ctrl && e.key === Qt.Key_P) {
            Overlay.pin()
        } else if (ctrl && e.key === Qt.Key_L) {
            Overlay.scrollFromTool()
        } else if (!ctrl && !alt && e.text.length === 1 && Overlay.toolKey(e.text)) {
            bar.closePopover()
        } else {
            return
        }
        e.accepted = true
    }

    DimMask { anchors.fill: parent; hole: tool.hole; color: tool.dim }

    // Annotations, clipped to the selection (drawn by Rust, see AnnotationCanvas).
    AnnotationCanvas {
        anchors.fill: parent
        visible: tool.hasSelection
        screenIndex: tool.screenIndex
        revision: Overlay.annotationRev
    }

    // Crosshair guides follow the pointer until a region exists.
    Item {
        anchors.fill: parent
        visible: Overlay.crosshairGuides && tool.pointerHere && Overlay.activeScreen < 0
        Rectangle { x: 0; y: Math.round(Overlay.pointer.y); width: parent.width; height: 1; color: Qt.rgba(169 / 255, 157 / 255, 1, 0.45) }
        Rectangle { x: Math.round(Overlay.pointer.x); y: 0; width: 1; height: parent.height; color: Qt.rgba(169 / 255, 157 / 255, 1, 0.45) }
    }

    // Window under the pointer: dashed outline and `Title · W × H`.
    Shape {
        visible: tool.hovering && !tool.hasSelection
        anchors.fill: parent
        ShapePath {
            strokeColor: tool.outline
            strokeWidth: 2
            fillColor: "transparent"
            strokeStyle: ShapePath.DashLine
            dashPattern: [3, 2.5]
            startX: Overlay.hoverRect.x; startY: Overlay.hoverRect.y
            PathLine { x: Overlay.hoverRect.x + Overlay.hoverRect.width; y: Overlay.hoverRect.y }
            PathLine { x: Overlay.hoverRect.x + Overlay.hoverRect.width; y: Overlay.hoverRect.y + Overlay.hoverRect.height }
            PathLine { x: Overlay.hoverRect.x; y: Overlay.hoverRect.y + Overlay.hoverRect.height }
            PathLine { x: Overlay.hoverRect.x; y: Overlay.hoverRect.y }
        }
    }
    SizeLabel {
        visible: tool.hovering && !tool.hasSelection
        region: Overlay.hoverRect
        text: Overlay.hoverLabel
    }

    // The selection: outline, handles in the edit phase, and its size.
    Rectangle {
        visible: tool.hasSelection
        readonly property real w: tool.editing ? 1.5 : 2
        x: tool.sel.x - w / 2
        y: tool.sel.y - w / 2
        width: tool.sel.width + w
        height: tool.sel.height + w
        color: "transparent"
        border.color: tool.outline
        border.width: w
    }
    Repeater {
        model: tool.editing ? [[0, 0], [0.5, 0], [1, 0], [1, 0.5], [1, 1], [0.5, 1], [0, 1], [0, 0.5]] : []
        delegate: Rectangle {
            required property var modelData
            width: 9; height: 9; radius: 4.5
            x: tool.sel.x + tool.sel.width * modelData[0] - 4.5
            y: tool.sel.y + tool.sel.height * modelData[1] - 4.5
            color: "white"
            border.color: Theme.accent
            border.width: 1.5
        }
    }
    SizeLabel {
        visible: tool.hasSelection
        region: tool.sel
        text: Overlay.sizeLabel
    }

    MouseArea {
        anchors.fill: parent
        hoverEnabled: true
        acceptedButtons: Qt.LeftButton
        cursorShape: Overlay.cursor
        onPositionChanged: (m) => Overlay.pointerMoved(tool.screenIndex, m.x, m.y,
                                                       (m.modifiers & Qt.ShiftModifier) !== 0)
        onPressed: (m) => {
            bar.closePopover()
            Overlay.pointerPressed(tool.screenIndex, m.x, m.y)
        }
        onReleased: (m) => Overlay.pointerReleased(tool.screenIndex, m.x, m.y)
    }

    TextEditor {
        target: Overlay
        active: tool.typing
    }

    HintBar {
        visible: !tool.editing && Overlay.activeScreen < 0 && Overlay.focusScreen === tool.screenIndex
        HintBar.Hint { icon: "screenshot"; text: "Screenshot"; strong: true }
        HintBar.Hint { text: "Drag to select" }
        HintBar.Hint { text: "Click a window to snap"; visible: Overlay.canSnap }
        HintBar.Hint { key: "Space"; text: "full screen" }
        HintBar.Hint { key: "Esc"; text: "cancel" }
    }

    // Under the selection; above it when there is no room; inside it as a last resort.
    CaptureToolbar {
        id: bar
        visible: tool.editing && !Overlay.dragging
        readonly property real m: 10
        readonly property real below: tool.sel.y + tool.sel.height + m
        readonly property real above: tool.sel.y - height - m - 26
        readonly property bool fitsBelow: below + height <= tool.height - 8
        x: Math.max(8, Math.min(tool.width - width - 8, tool.sel.x + tool.sel.width / 2 - width / 2))
        y: fitsBelow ? below
            : above >= 8 ? above
            : tool.sel.y + tool.sel.height - height - m
        // Popovers open towards the selection: up from below it, down from above it.
        popDirection: fitsBelow || above < 8 ? "up" : "down"
    }
}
