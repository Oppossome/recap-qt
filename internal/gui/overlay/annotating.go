package overlay

import (
	"fmt"
	"image"
	"log/slog"
	"time"

	"github.com/diamondburned/gotk4/pkg/cairo"
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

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
	// toolbar and text are the GTK widgets; nil in tests.
	toolbar *editor.Toolbar
	text    *editor.TextInput

	resizing   int // selection handle being dragged, or -1
	resizeFrom image.Rectangle
	drawing    bool // a press was forwarded to the controller
	swallowing bool // a press only closed a popover; ignore until release
	movingSel  bool // dragging the whole selection with the hand tool
	moveStart  image.Point
	lastPress  time.Time
	lastX      float64
	lastY      float64

	preview    *cairo.Surface
	previewKey previewKey
	layoutKey  layoutKey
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
	a.toolbar = editor.NewToolbar(a.ctrl, func(act editor.Action) { o.after(o.finish(act)) }, o.sync)
	o.overlay.AddOverlay(a.toolbar.Widget())
	a.text = editor.NewTextInput(o.overlay, a.ctrl, func() {
		o.sync()
		if !a.text.Editing() {
			o.canvas.GrabFocus()
		}
	})
}

// annotationDestroy releases the toolbar's popovers with the window.
func (o *overlayUI) annotationDestroy() {
	if o.annotation.toolbar != nil {
		o.annotation.toolbar.Destroy()
	}
}

// viewport maps image pixels to the window. Fullscreen windows keep the
// image's aspect ratio, so one scale suffices.
func (o *overlayUI) viewport() editor.Viewport {
	return editor.Viewport{Scale: o.view().sx}
}

// annotationKey applies the annotation shortcuts.
func (o *overlayUI) annotationKey(k ui.Key) outcome {
	act, _ := editor.HandleKey(k, o.annotation.ctrl, o.annotation.toolbar)
	return o.finish(act)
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
	sel := annotate.RectFromImage(a.sel)
	img, err := render.Render(o.imgPixels, a.ctrl.History().Current().WithCrop(&sel), render.Options{ApplyCrop: true})
	if err != nil {
		o.resultErr = fmt.Errorf("render capture: %w", err)
		return outcomeFinished
	}
	o.result = Result{Image: img, Rect: a.sel, Action: action}
	return outcomeFinished
}

func (o *overlayUI) annotationPress(x, y float64, now time.Time) {
	a := &o.annotation
	vp := o.viewport()
	p := vp.ToImage(x, y)
	pi := image.Pt(int(p.X), int(p.Y))
	// A click outside an open popover only closes it.
	if a.toolbar != nil && a.toolbar.ClosePopover() {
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

func (o *overlayUI) annotationCancel() {
	a := &o.annotation
	a.resizing, a.drawing, a.swallowing, a.movingSel = -1, false, false, false
	if a.ctrl.Dragging() {
		a.ctrl.Escape()
	}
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
	a.toolbar.Fit(o.winSize.X - 2*toolbarMargin)
}

// annotationLayout repositions the toolbar and the text box.
func (o *overlayUI) annotationLayout() {
	a := &o.annotation
	if !a.active || a.toolbar == nil {
		return
	}
	// Overlay children are placed in childPosition. Moving the selection
	// or the text box does not change their size, so GTK would not lay
	// them out again by itself; ask only when a position input changed, as
	// a layout on every redraw costs a frame each time.
	key := layoutKey{sel: a.sel, win: o.winSize, text: a.text.Position().Min}
	if key != a.layoutKey {
		a.layoutKey = key
		o.overlay.QueueAllocate()
	}
}

// toolbarMargin keeps the toolbar this far from the selection and the
// screen edges.
const toolbarMargin = 8

// layoutKey is what decides where the overlay's children go.
type layoutKey struct {
	sel  image.Rectangle
	win  image.Point
	text image.Point
}

// childPosition places the toolbar and the text box, which follow the
// selection and the edited text. Other children (the mode bar) use their
// alignment. The rectangle is never nil, even when ok is false: gotk4's
// signal marshaller copies it unconditionally.
func (o *overlayUI) childPosition(w gtk.Widgetter) (*gdk.Rectangle, bool) {
	unplaced := gdk.NewRectangle(0, 0, 0, 0)
	a := &o.annotation
	if !a.active || a.toolbar == nil {
		return &unplaced, false
	}
	var r image.Rectangle
	switch obj := coreglib.BaseObject(w).Native(); obj {
	case coreglib.BaseObject(a.toolbar.Widget()).Native():
		tb := a.toolbar.Widget()
		_, width, _, _ := tb.Measure(gtk.OrientationHorizontal, -1)
		_, height, _, _ := tb.Measure(gtk.OrientationVertical, width)
		selWin := o.viewport().RectToScreen(annotate.RectFromImage(a.sel))
		pos := placeToolbar(selWin, image.Pt(width, height), o.winSize, toolbarMargin)
		r = image.Rectangle{Min: pos, Max: pos.Add(image.Pt(width, height))}
	case coreglib.BaseObject(a.text.Widget()).Native():
		r = a.text.Position()
	default:
		return &unplaced, false
	}
	rect := gdk.NewRectangle(r.Min.X, r.Min.Y, r.Dx(), r.Dy())
	return &rect, true
}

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
	if a.preview != nil {
		// Free the C buffer now; the GC does not see its size and would
		// let many full-selection surfaces pile up during a drag.
		a.preview.Close()
	}
	a.preview = ui.Surface(img)
}

func (o *overlayUI) drawAnnotating(cr *cairo.Context) {
	a := &o.annotation
	vp := o.viewport()
	full := image.Rectangle{Max: o.winSize}

	// Frozen screen, dimmed outside the selection.
	o.drawFrozen(cr)
	selWin := vp.RectToScreen(annotate.RectFromImage(a.sel))
	ui.DimOutside(cr, full, selWin, ui.Dim)

	// Annotated selection.
	o.refreshPreview()
	if a.preview != nil {
		origin := vp.ToScreen(annotate.RectFromImage(a.sel).Min)
		cr.Save()
		cr.Rectangle(float64(selWin.Min.X), float64(selWin.Min.Y), float64(selWin.Dx()), float64(selWin.Dy()))
		cr.Clip()
		cr.Translate(origin.X, origin.Y)
		cr.Scale(vp.Scale, vp.Scale)
		cr.SetSourceSurface(a.preview, 0, 0)
		cr.Paint()
		cr.Restore()
	}

	ui.StrokeRect(cr, selWin.Inset(-2), 2, ui.Colors().Accent)
	for _, h := range SelectionHandles(a.sel) {
		editor.DrawHandle(cr, vp.ToScreen(annotate.Pt(float64(h.X), float64(h.Y))))
	}
	editor.DrawShapeSelection(cr, a.ctrl, vp)
	editor.DrawTextBox(cr, a.ctrl, vp)
	o.annotationSizeBadge(cr, selWin)
}

// annotationSizeBadge shows the selection size above its top-left corner,
// or inside it when the selection touches the top of the screen.
func (o *overlayUI) annotationSizeBadge(cr *cairo.Context, selWin image.Rectangle) {
	sz := o.annotation.sel.Size()
	const gap = 6
	ui.DrawBadge(cr, fmt.Sprintf("%d × %d", sz.X, sz.Y), 12, ui.Colors().Bg, func(badge image.Point) image.Point {
		p := image.Pt(selWin.Min.X, selWin.Min.Y-gap-badge.Y)
		if p.Y < 0 {
			p = selWin.Min.Add(image.Pt(gap, gap))
		}
		return p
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
