package overlay

import (
	"fmt"
	"image"
	"image/draw"
	"log/slog"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/annotate"
	"github.com/Oppossome/goshot/internal/annotate/render"
	"github.com/Oppossome/goshot/internal/gui/editor"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

// annotationState is the overlay's Annotating phase: the selection is fixed
// (but resizable) and the user draws on the frozen screen inside it.
type annotationState struct {
	active bool
	sel    image.Rectangle // image pixels
	ctrl   *editor.Controller
	// toolbar and text are the Qt widgets; nil in tests.
	toolbar *annotToolbar
	text    *editor.TextInput

	resizing   int // selection handle being dragged, or -1
	resizeFrom image.Rectangle
	drawing    bool // a press was forwarded to the controller
	swallowing bool // a press only closed the style panel; ignore until release
	movingSel  bool // dragging the whole selection with the hand tool
	moveStart  image.Point
	lastPress  time.Time
	lastX      float64
	lastY      float64

	preview    *qt.QImage
	previewKey previewKey
}

// previewKey identifies the rendered preview so it is redrawn only when the
// annotations or the selection change.
type previewKey struct {
	revision int
	sel      image.Rectangle
	valid    bool
}

const (
	doubleClickTime = 400 * time.Millisecond
	handleHitDp     = 8 // how close to a selection handle a press grabs it
)

func (o *overlayUI) startAnnotating(sel image.Rectangle) {
	o.annotation = annotationState{active: true, sel: sel, ctrl: editor.NewController(), resizing: -1}
	o.annotation.ctrl.SetTolerance(6 / o.viewport().Scale)
	if o.win == nil {
		return
	}
	a := &o.annotation
	a.toolbar = newAnnotToolbar(o.win.QWidget, a.ctrl, func(act editor.Action) { o.after(o.finish(act)) }, o.sync)
	a.toolbar.pill.Show()
	a.text = editor.NewTextInput(o.win.QWidget, a.ctrl, func() {
		o.sync()
		if !a.text.Editing() {
			o.win.SetFocus()
		}
	})
}

// viewport maps image pixels to the window. Fullscreen windows keep the
// image's aspect ratio, so one scale suffices.
func (o *overlayUI) viewport() editor.Viewport {
	return editor.Viewport{Scale: o.view().sx}
}

// annotationKey applies the annotation shortcuts.
func (o *overlayUI) annotationKey(k ui.Key) outcome {
	a := &o.annotation
	switch {
	case k.Code == qt.Key_Escape && k.Plain():
		if a.toolbar != nil && a.toolbar.ClosePopup() {
			return outcomePending
		}
		if !a.ctrl.Escape() {
			return outcomeCancelled
		}
		return outcomePending
	case k.IsEnter() && k.Plain():
		return o.finish(editor.ActionCommit)
	case k.Ctrl() && k.Code == qt.Key_P:
		return o.finish(editor.ActionPin)
	}
	editor.HandleKey(k, a.ctrl)
	return outcomePending
}

// finish turns a toolbar/keyboard action into the overlay's result.
func (o *overlayUI) finish(act editor.Action) outcome {
	a := &o.annotation
	var action Action
	switch act {
	case editor.ActionCancel:
		return outcomeCancelled
	case editor.ActionCommit:
		action = Commit
	case editor.ActionPin:
		action = PinOnly
	default:
		return outcomePending
	}
	a.ctrl.CommitText()
	st := a.ctrl.History().Current()
	sel := annotate.RectFromImage(a.sel)
	img, err := render.Render(o.imgPixels, st.WithCrop(&sel), render.Options{ApplyCrop: true})
	if err != nil {
		o.resultErr = fmt.Errorf("render capture: %w", err)
		return outcomeFinished
	}
	o.result = Result{Image: img, Rect: a.sel, Action: action, Base: o.selectionPixels(), Shapes: selectionShapes(st, a.sel.Min)}
	return outcomeFinished
}

// selectionPixels copies the selected area of the frozen screen, without
// annotations.
func (o *overlayUI) selectionPixels() *image.RGBA {
	sel := o.annotation.sel
	base := image.NewRGBA(image.Rect(0, 0, sel.Dx(), sel.Dy()))
	draw.Draw(base, base.Rect, o.imgPixels, sel.Min, draw.Src)
	return base
}

// selectionShapes moves st's shapes from screen to selection pixels.
func selectionShapes(st annotate.State, origin image.Point) annotate.State {
	d := annotate.Pt(-float64(origin.X), -float64(origin.Y))
	shapes := make([]annotate.Shape, len(st.Shapes))
	for i, s := range st.Shapes {
		shapes[i] = s.Translate(d)
	}
	return annotate.State{Shapes: shapes}
}

func (o *overlayUI) annotationPress(x, y float64, now time.Time) {
	a := &o.annotation
	vp := o.viewport()
	p := vp.ToImage(x, y)
	pi := image.Pt(int(p.X), int(p.Y))
	// A click outside the open style panel only closes it.
	if a.toolbar != nil && a.toolbar.ClosePopup() {
		a.swallowing = true
		return
	}
	// The selected shape's handles win over the selection's.
	if !a.ctrl.OnShapeHandle(p) {
		if h := HandleAt(a.sel, pi, int(handleHitDp/vp.Scale)); h >= 0 {
			a.resizing, a.resizeFrom = h, a.sel
			return
		}
	}
	dx, dy := x-a.lastX, y-a.lastY
	double := now.Sub(a.lastPress) < doubleClickTime && dx*dx+dy*dy < 25
	a.lastPress, a.lastX, a.lastY = now, x, y
	if double {
		a.ctrl.DoubleClick(p)
		return
	}
	// With the hand tool, dragging empty space inside the selection moves
	// the selection. Press still runs so it deselects shapes.
	if a.ctrl.Tool() == editor.ToolSelect && !a.ctrl.ShapeAt(p) && pi.In(a.sel) {
		a.ctrl.Press(p)
		a.movingSel, a.moveStart, a.resizeFrom = true, pi, a.sel
		return
	}
	a.ctrl.Press(p)
	a.drawing = true
}

func (o *overlayUI) annotationDrag(x, y float64, shift bool) {
	a := &o.annotation
	if a.swallowing {
		return
	}
	p := o.viewport().ToImage(x, y)
	pi := image.Pt(int(p.X), int(p.Y))
	switch {
	case a.resizing >= 0:
		a.sel = ResizeSelection(a.resizeFrom, a.resizing, pi, o.imgPixels.Rect)
	case a.movingSel:
		a.sel = MoveSelection(a.resizeFrom, pi.Sub(a.moveStart), o.imgPixels.Rect)
	case a.drawing:
		a.ctrl.Drag(p, shift)
	}
}

func (o *overlayUI) annotationRelease(x, y float64, shift bool) {
	a := &o.annotation
	if a.swallowing {
		a.swallowing = false
		return
	}
	if a.drawing {
		a.drawing = false
		a.ctrl.Release(o.viewport().ToImage(x, y), shift)
		return
	}
	// A resize or move ends where the last drag would have put it.
	o.annotationDrag(x, y, shift)
	a.resizing, a.movingSel = -1, false
}

var handleCursors = [handleCount]string{
	"nw-resize", "n-resize", "ne-resize", "e-resize",
	"se-resize", "s-resize", "sw-resize", "w-resize",
}

// annotationCursor is the cursor at (x, y): resize over the selection's
// handles, a hand over the selection with the hand tool, else the tool's.
func (o *overlayUI) annotationCursor(x, y float64) string {
	a := &o.annotation
	vp := o.viewport()
	p := vp.ToImage(x, y)
	pi := image.Pt(int(p.X), int(p.Y))
	if a.resizing >= 0 {
		return handleCursors[a.resizing]
	}
	if h := HandleAt(a.sel, pi, int(handleHitDp/vp.Scale)); h >= 0 && !a.ctrl.OnShapeHandle(p) {
		return handleCursors[h]
	}
	switch a.ctrl.Tool() {
	case editor.ToolSelect:
		switch {
		case a.movingSel:
			return "grabbing"
		case pi.In(a.sel) && !a.ctrl.ShapeAt(p):
			return "grab"
		default:
			return "default"
		}
	case editor.ToolText:
		return "text"
	default:
		return "crosshair"
	}
}

// annotationSync updates the toolbar and the text box from the state.
func (o *overlayUI) annotationSync() {
	a := &o.annotation
	if !a.active || a.toolbar == nil {
		return
	}
	a.toolbar.Sync()
	a.text.Sync(o.viewport())
}

// annotationLayout moves the toolbar (and its style panel) next to the
// selection.
func (o *overlayUI) annotationLayout() {
	a := &o.annotation
	if !a.active || a.toolbar == nil {
		return
	}
	selWin := o.viewport().RectToScreen(annotate.RectFromImage(a.sel))
	at := placeToolbar(selWin, a.toolbar.Size(), o.winSize, toolbarMargin)
	a.toolbar.Place(at, o.winSize)
}

// toolbarMargin keeps the toolbar this far from the selection and the
// screen edges.
const toolbarMargin = 8

// refreshPreview re-renders the selection when annotations or the
// selection changed. Only the selected area is rendered, which keeps
// drawing responsive on large screens.
func (o *overlayUI) refreshPreview() {
	a := &o.annotation
	key := previewKey{revision: a.ctrl.Revision(), sel: a.sel, valid: true}
	if key == a.previewKey {
		return
	}
	st, hide := a.ctrl.Preview()
	sel := annotate.RectFromImage(a.sel)
	img, err := render.Render(o.imgPixels, st.WithCrop(&sel), render.Options{ApplyCrop: true, Hide: hide})
	if err != nil {
		slog.Error("render annotation preview", "err", err)
		return
	}
	a.previewKey = key
	a.preview = ui.QImage(img)
}

func (o *overlayUI) drawAnnotating(p *qt.QPainter) {
	a := &o.annotation
	vp := o.viewport()
	full := image.Rectangle{Max: o.winSize}

	// Frozen screen, dimmed outside the selection.
	o.drawFrozen(p)
	selWin := vp.RectToScreen(annotate.RectFromImage(a.sel))
	ui.DimOutside(p, full, selWin, ui.Dim)

	// Annotated selection.
	o.refreshPreview()
	if a.preview != nil {
		p.DrawImage6(ui.QRect(selWin), a.preview)
	}

	ui.StrokeRect(p, selWin.Inset(-2), 2, ui.Colors().Accent)
	for _, h := range SelectionHandles(a.sel) {
		editor.PaintHandle(p, vp.ToScreen(annotate.Pt(float64(h.X), float64(h.Y))))
	}
	editor.PaintShapeSelection(p, a.ctrl, vp)
	editor.PaintTextBox(p, a.ctrl, vp)
	o.annotationSizeBadge(p, selWin)
}

// annotationSizeBadge shows the selection size above its top-left corner,
// or inside it when the selection touches the top of the screen.
func (o *overlayUI) annotationSizeBadge(p *qt.QPainter, selWin image.Rectangle) {
	sz := o.annotation.sel.Size()
	const gap = 6
	ui.DrawBadge(p, fmt.Sprintf("%d × %d", sz.X, sz.Y), 12, ui.Colors().Bg, func(badge image.Point) image.Point {
		at := image.Pt(selWin.Min.X, selWin.Min.Y-gap-badge.Y)
		if at.Y < 0 {
			at = selWin.Min.Add(image.Pt(gap, gap))
		}
		return at
	})
}

// placeToolbar positions a toolbar of size below the selection, centred on
// it. It moves above the selection when there is no room below, and inside
// the selection's bottom edge when there is no room above either. It always
// stays on screen.
func placeToolbar(sel image.Rectangle, size, win image.Point, gap int) image.Point {
	x := (sel.Min.X+sel.Max.X)/2 - size.X/2
	x = max(gap, min(x, win.X-size.X-gap))
	y := sel.Max.Y + gap
	if y+size.Y > win.Y-gap {
		y = sel.Min.Y - gap - size.Y
		if y < gap {
			y = sel.Max.Y - gap - size.Y
		}
	}
	y = max(0, min(y, win.Y-size.Y))
	return image.Pt(max(0, x), y)
}
