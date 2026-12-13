import QtQuick
import QtQuick.Shapes
import Recap

// Scrolling capture (09) on one live screen: choose the area that scrolls (drag, or click a
// window), then capture while the page is scrolled under it. While capturing the window
// takes input only on the toolbar, so the wheel, the scroll bar and the keys reach the app;
// nothing is drawn inside the area, so it never ends up in the frames.
Item {
    id: mode

    property int screenIndex: 0
    // The overlay window's name (input region, keyboard, shape).
    property string windowName

    readonly property string phase: Overlay.scrollPhase
    readonly property bool choosing: phase === "select"
    readonly property bool capturing: phase === "capturing" || phase === "finishing"
    readonly property bool mine: Overlay.activeScreen === screenIndex
    readonly property bool pointerHere: Overlay.pointerScreen === screenIndex
    readonly property bool hovering: choosing && pointerHere && Overlay.hoverLabel !== "" && !mine
    readonly property rect sel: Overlay.selection
    readonly property rect hole: mine ? sel : hovering ? Overlay.hoverRect : Qt.rect(0, 0, 0, 0)
    readonly property color tint: Theme.accent2
    readonly property color outline: Overlay.scrollGap ? Theme.red : tint

    Keys.onPressed: (e) => {
        const ctrl = e.modifiers & Qt.ControlModifier
        if (e.key === Qt.Key_Escape) Overlay.escape()
        else if (!capturing) return
        else if (e.key === Qt.Key_Return || e.key === Qt.Key_Enter) Overlay.confirm()
        else if (ctrl && e.key === Qt.Key_C) Overlay.copy()
        else if (ctrl && e.key === Qt.Key_S) Overlay.save()
        else if (ctrl && e.key === Qt.Key_E) Overlay.openEditor()
        else return
        e.accepted = true
    }

    DimMask {
        anchors.fill: parent
        visible: mode.choosing || (mode.capturing && mode.mine)
        hole: mode.hole
        color: Theme.overlayDim(mode.choosing ? 0.5 : 0.45)
    }

    // Choosing: crosshair guides, the window under the pointer, the dragged area.
    Item {
        anchors.fill: parent
        visible: mode.choosing && Overlay.crosshairGuides && mode.pointerHere && !mode.mine
        Rectangle { x: 0; y: Math.round(Overlay.pointer.y); width: parent.width; height: 1; color: Qt.rgba(169 / 255, 157 / 255, 1, 0.45) }
        Rectangle { x: Math.round(Overlay.pointer.x); y: 0; width: 1; height: parent.height; color: Qt.rgba(169 / 255, 157 / 255, 1, 0.45) }
    }
    Shape {
        visible: mode.hovering
        anchors.fill: parent
        ShapePath {
            strokeColor: mode.tint
            strokeWidth: 2
            fillColor: "transparent"
            strokeStyle: ShapePath.DashLine
            dashPattern: [3, 2.5]
            PathRectangle { x: Overlay.hoverRect.x; y: Overlay.hoverRect.y; width: Overlay.hoverRect.width; height: Overlay.hoverRect.height }
        }
    }
    SizeLabel {
        visible: mode.hovering
        region: Overlay.hoverRect
        text: "Scroll area  ·  " + Overlay.hoverLabel
    }
    Rectangle {
        visible: mode.choosing && mode.mine
        x: mode.sel.x - 1; y: mode.sel.y - 1
        width: mode.sel.width + 2; height: mode.sel.height + 2
        color: "transparent"
        border.color: mode.tint
        border.width: 2
    }
    SizeLabel {
        visible: mode.choosing && mode.mine
        region: mode.sel
        text: Overlay.sizeLabel
    }

    MouseArea {
        anchors.fill: parent
        enabled: mode.choosing
        hoverEnabled: true
        acceptedButtons: Qt.LeftButton
        cursorShape: Qt.CrossCursor
        onPositionChanged: (m) => Overlay.pointerMoved(mode.screenIndex, m.x, m.y, false)
        onPressed: (m) => { mode.forceActiveFocus(); Overlay.pointerPressed(mode.screenIndex, m.x, m.y) }
        onReleased: (m) => Overlay.pointerReleased(mode.screenIndex, m.x, m.y)
    }

    // Capturing: a marching outline just outside the area (purple; red while there is a
    // gap), with marks on its sides where the fixed header ends.
    Item {
        id: border
        visible: mode.capturing && mode.mine
        readonly property real g: 3
        readonly property real lineWidth: 2
        x: mode.sel.x - g
        y: mode.sel.y - g
        width: mode.sel.width + 2 * g
        height: mode.sel.height + 2 * g
        property real offset: 0
        NumberAnimation on offset {
            running: border.visible && mode.phase === "capturing"
            from: 0; to: -14; duration: 560; loops: Animation.Infinite
        }
        Shape {
            anchors.fill: parent
            ShapePath {
                strokeColor: mode.outline
                strokeWidth: border.lineWidth
                fillColor: "transparent"
                strokeStyle: ShapePath.DashLine
                dashPattern: [4, 3]
                dashOffset: border.offset
                PathRectangle { x: 0; y: 0; width: border.width; height: border.height }
            }
        }
        // Header marks: short ticks outside the outline, level with the header's end.
        Repeater {
            model: Overlay.scrollHeader > 0 ? 2 : 0
            delegate: Rectangle {
                required property int index
                x: index === 0 ? -8 : border.width + 2
                y: border.g + Overlay.scrollHeader - 1
                width: 6; height: 2
                color: mode.tint
            }
        }
    }

    // The size of the image so far, above the area.
    SizeLabel {
        id: sizeTag
        visible: mode.capturing && mode.mine
        region: Qt.rect(mode.sel.x - border.g, mode.sel.y - border.g, mode.sel.width + 2 * border.g, mode.sel.height + 2 * border.g)
        // Never inside the area (it would be captured): beside the toolbar instead.
        x: region.y > 30 ? region.x : toolbar.x + toolbar.width + 8
        y: region.y > 30 ? region.y - 27 : toolbar.y + (toolbar.height - height) / 2
        text: Theme.px(Overlay.scrollWidth) + " × " + Theme.px(Overlay.scrollHeight)
            + (Overlay.scrollHeader > 0 ? "  ·  header kept once" : "")
    }

    ScrollToolbar {
        id: toolbar
        visible: mode.capturing && mode.mine
        readonly property real m: 12
        readonly property real below: mode.sel.y + mode.sel.height + m
        readonly property real above: mode.sel.y - height - m
        x: Math.max(8, Math.min(mode.width - width - 8, mode.sel.x + mode.sel.width / 2 - width / 2))
        // Under the area; above it; inside it as a last resort.
        y: below + height <= mode.height - 8 ? below
            : above >= 8 ? above
            : mode.sel.y + mode.sel.height - height - m
        onClickedBar: mode.forceActiveFocus()
    }

    ScrollPreviewPanel {
        id: preview
        visible: mode.capturing && mode.mine
        readonly property real m: 12
        // Left of the area if there is room, else right of it, else at the left edge.
        x: mode.sel.x - width - m >= 8 ? mode.sel.x - width - m
            : mode.sel.x + mode.sel.width + m <= mode.width - width - 8 ? mode.sel.x + mode.sel.width + m
            : 8
        y: Math.max(8, mode.sel.y)
        // Clear of the toolbar when they line up.
        readonly property bool overBar: x < toolbar.x + toolbar.width && x + width > toolbar.x && toolbar.y > y
        maxStrip: Math.max(80, (overBar ? toolbar.y - 10 : mode.height - 8) - y - 84)
    }

    // While capturing only the toolbar takes the pointer; the rest passes through to the
    // app being scrolled.
    readonly property rect inputRegion: mode.capturing && mode.mine && toolbar.visible
        ? Qt.rect(toolbar.x, toolbar.y, toolbar.width, toolbar.height) : Qt.rect(0, 0, 0, 0)
    onInputRegionChanged: Overlay.setInputRegion(windowName, inputRegion.x, inputRegion.y,
                                                 inputRegion.width, inputRegion.height)

    // What the window draws while capturing, for where it is cut down to that (X11 without
    // a compositing manager, Windows): the outline, the size tag, the toolbar and the preview.
    readonly property var shapeRects: {
        if (!mode.capturing || !mode.mine) return []
        const s = mode.sel, g = border.g, w = border.lineWidth
        const x0 = s.x - g - w, y0 = s.y - g - w, x1 = s.x + s.width + g + w, y1 = s.y + s.height + g + w
        const out = [[x0, y0, x1 - x0, 2 * w], [x0, y1 - 2 * w, x1 - x0, 2 * w],
                     [x0 - 8, y0, 2 * w + 8, y1 - y0], [x1 - 2 * w, y0, 2 * w + 8, y1 - y0]]
        out.push([sizeTag.x, sizeTag.y, sizeTag.width, sizeTag.height])
        out.push([toolbar.x, toolbar.y, toolbar.width, toolbar.height])
        out.push([preview.x, preview.y, preview.width, preview.height])
        return out
    }
    onShapeRectsChanged: Overlay.setShape(windowName, JSON.stringify(shapeRects))

    HintBar {
        visible: mode.choosing && Overlay.focusScreen === mode.screenIndex
        HintBar.Hint { icon: "scroll"; text: "Scrolling capture"; strong: true }
        HintBar.Hint { text: "Drag over the part that scrolls" }
        HintBar.Hint { text: "Click a window to use its whole scroll area"; visible: Overlay.canSnap }
        HintBar.Hint { key: "Esc"; text: "cancel" }
    }
}
