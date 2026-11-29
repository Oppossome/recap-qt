package overlay

import (
	"fmt"
	"image"
	"log/slog"
	"time"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"

	"github.com/Oppossome/goshot/internal/annotate"
	"github.com/Oppossome/goshot/internal/annotate/render"
	"github.com/Oppossome/goshot/internal/gui/editor"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

// annotationState is the overlay's Annotating phase: the selection is fixed
// (but resizable) and the user draws on the frozen screen inside it.
type annotationState struct {
	active  bool
	sel     image.Rectangle // image pixels
	ctrl    *editor.Controller
	toolbar editor.Toolbar
	text    editor.TextInput

	resizing   int // selection handle being dragged, or -1
	resizeFrom image.Rectangle
	drawing    bool // a press was forwarded to the controller
	swallowing bool // a press only closed a popover; ignore until release
	movingSel  bool // dragging the whole selection with the hand tool
	moveStart  image.Point
	lastPress  time.Time
	lastPos    f32.Point

	preview    paint.ImageOp
	previewKey previewKey
}

// previewKey identifies the rendered preview so it is redrawn only when the
// annotations or the selection change.
type previewKey struct {
	revision int
	sel      image.Rectangle
	valid    bool
}

const doubleClickTime = 400 * time.Millisecond

func (o *overlayUI) startAnnotating(sel image.Rectangle) {
	o.annotation = annotationState{active: true, sel: sel, ctrl: editor.NewController(), resizing: -1}
}

func (o *overlayUI) layoutAnnotating(gtx layout.Context, v view) outcome {
	a := &o.annotation
	size := gtx.Constraints.Max
	full := image.Rectangle{Max: size}
	// Fullscreen windows keep the image's aspect ratio, so one scale suffices.
	vp := editor.Viewport{Scale: float64(v.sx)}
	a.ctrl.SetTolerance(float64(gtx.Dp(6)) / vp.Scale)

	// Toolbar clicks and keys from the previous frame.
	act := a.toolbar.Update(gtx, a.ctrl)
	if act == editor.ActionNone {
		act = editor.HandleKeys(gtx, o, a.ctrl, &a.toolbar)
	}
	// Keyboard focus belongs to the text box while typing, the colour
	// picker's hex field while editing it, and the overlay otherwise.
	var focus event.Tag = o
	if tag := a.toolbar.FocusTag(); tag != nil {
		focus = tag
	}
	a.text.Update(gtx, a.ctrl, focus)
	if res := o.finish(act); res != outcomePending {
		return res
	}
	o.handleAnnotatingPointer(gtx, full, vp)

	// Frozen screen, dimmed outside the selection.
	st := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(v.sx, v.sy))).Push(gtx.Ops)
	o.img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	selWin := vp.RectToScreen(annotate.RectFromImage(a.sel))
	ui.DimOutside(gtx.Ops, full, selWin, ui.Dim)

	// Annotated selection.
	o.refreshPreview()
	if a.preview.Size() != (image.Point{}) {
		origin := vp.ToScreen(annotate.RectFromImage(a.sel).Min)
		cl := clip.Rect(selWin).Push(gtx.Ops)
		aff := f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(v.sx, v.sx)).Offset(f32.Pt(float32(origin.X), float32(origin.Y)))
		st := op.Affine(aff).Push(gtx.Ops)
		a.preview.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
		st.Pop()
		cl.Pop()
	}

	ui.StrokeRect(gtx.Ops, selWin.Inset(-max(1, gtx.Dp(1.5))), max(1, gtx.Dp(1.5)), ui.Accent)
	o.selectionHandles(gtx, vp)
	editor.DrawShapeSelection(gtx, a.ctrl, vp)
	a.text.Layout(gtx, o.th, a.ctrl, vp)
	o.annotationSizeBadge(gtx, selWin)
	o.layoutToolbar(gtx, selWin)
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
	case editor.ActionCopy:
		action = CopyOnly
	case editor.ActionSave:
		action = SaveOnly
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
	a.preview = paint.NewImageOp(img)
}

func (o *overlayUI) handleAnnotatingPointer(gtx layout.Context, full image.Rectangle, vp editor.Viewport) {
	a := &o.annotation
	area := clip.Rect(full).Push(gtx.Ops)
	event.Op(gtx.Ops, o)
	toolCursor(a.ctrl.Tool()).Add(gtx.Ops)
	area.Pop()
	if a.ctrl.Tool() == editor.ToolSelect {
		cursor := pointer.CursorGrab
		if a.movingSel {
			cursor = pointer.CursorGrabbing
		}
		sa := clip.Rect(vp.RectToScreen(annotate.RectFromImage(a.sel))).Push(gtx.Ops)
		cursor.Add(gtx.Ops)
		sa.Pop()
	}

	handleTol := int(float64(gtx.Dp(8)) / vp.Scale)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: o, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		p := vp.ToImage(pe.Position)
		pi := image.Pt(int(p.X), int(p.Y))
		shift := pe.Modifiers.Contain(key.ModShift)
		switch pe.Kind {
		case pointer.Press:
			if !pe.Buttons.Contain(pointer.ButtonPrimary) {
				continue
			}
			gtx.Execute(key.FocusCmd{Tag: o})
			// A click outside an open popover only closes it.
			if a.toolbar.ClosePopover() {
				a.swallowing = true
				continue
			}
			// The selected shape's handles win over the selection's.
			if !a.ctrl.OnShapeHandle(p) {
				if h := HandleAt(a.sel, pi, handleTol); h >= 0 {
					a.resizing, a.resizeFrom = h, a.sel
					continue
				}
			}
			d := pe.Position.Sub(a.lastPos)
			double := gtx.Now.Sub(a.lastPress) < doubleClickTime && d.X*d.X+d.Y*d.Y < 25
			a.lastPress, a.lastPos = gtx.Now, pe.Position
			if double {
				a.ctrl.DoubleClick(p)
				continue
			}
			// With the hand tool, dragging empty space inside the selection
			// moves the selection. Press still runs so it deselects shapes.
			if a.ctrl.Tool() == editor.ToolSelect && !a.ctrl.ShapeAt(p) && pi.In(a.sel) {
				a.ctrl.Press(p)
				a.movingSel, a.moveStart, a.resizeFrom = true, pi, a.sel
				continue
			}
			a.ctrl.Press(p)
			a.drawing = true
		case pointer.Drag:
			if a.swallowing {
				continue
			}
			switch {
			case a.resizing >= 0:
				a.sel = ResizeSelection(a.resizeFrom, a.resizing, pi, o.imgPixels.Rect)
			case a.movingSel:
				a.sel = MoveSelection(a.resizeFrom, pi.Sub(a.moveStart), o.imgPixels.Rect)
			case a.drawing:
				a.ctrl.Drag(p, shift)
			}
		case pointer.Release:
			if a.swallowing {
				a.swallowing = false
				continue
			}
			switch {
			case a.resizing >= 0:
				a.sel = ResizeSelection(a.resizeFrom, a.resizing, pi, o.imgPixels.Rect)
				a.resizing = -1
			case a.movingSel:
				a.sel = MoveSelection(a.resizeFrom, pi.Sub(a.moveStart), o.imgPixels.Rect)
				a.movingSel = false
			case a.drawing:
				a.drawing = false
				a.ctrl.Release(p, shift)
			}
		case pointer.Cancel:
			a.resizing, a.drawing, a.swallowing, a.movingSel = -1, false, false, false
			if a.ctrl.Dragging() {
				a.ctrl.Escape()
			}
		}
	}
}

func toolCursor(t editor.Tool) pointer.Cursor {
	switch t {
	case editor.ToolSelect:
		return pointer.CursorDefault
	case editor.ToolText:
		return pointer.CursorText
	default:
		return pointer.CursorCrosshair
	}
}

var handleCursors = [handleCount]pointer.Cursor{
	pointer.CursorNorthWestResize, pointer.CursorNorthResize, pointer.CursorNorthEastResize, pointer.CursorEastResize,
	pointer.CursorSouthEastResize, pointer.CursorSouthResize, pointer.CursorSouthWestResize, pointer.CursorWestResize,
}

// selectionHandles draws the selection's resize handles with matching
// resize cursors.
func (o *overlayUI) selectionHandles(gtx layout.Context, vp editor.Viewport) {
	hit := gtx.Dp(8)
	for i, h := range SelectionHandles(o.annotation.sel) {
		c := vp.ToScreen(annotate.Pt(float64(h.X), float64(h.Y)))
		editor.DrawHandle(gtx, c)
		r := image.Rect(int(c.X)-hit, int(c.Y)-hit, int(c.X)+hit, int(c.Y)+hit)
		area := clip.Rect(r).Push(gtx.Ops)
		handleCursors[i].Add(gtx.Ops)
		area.Pop()
	}
}

// annotationSizeBadge shows the selection size above its top-left corner,
// or inside it when the selection touches the top of the screen.
func (o *overlayUI) annotationSizeBadge(gtx layout.Context, selWin image.Rectangle) {
	sz := o.annotation.sel.Size()
	gap := gtx.Dp(6)
	drawBadge(gtx, o.th, fmt.Sprintf("%d × %d", sz.X, sz.Y), func(badge image.Point) image.Point {
		p := image.Pt(selWin.Min.X, selWin.Min.Y-gap-badge.Y)
		if p.Y < 0 {
			p = selWin.Min.Add(image.Pt(gap, gap))
		}
		return p
	})
}

func (o *overlayUI) layoutToolbar(gtx layout.Context, selWin image.Rectangle) {
	a := &o.annotation
	margin := gtx.Dp(8)
	tgtx := gtx
	tgtx.Constraints = layout.Constraints{Max: gtx.Constraints.Max.Sub(image.Pt(2*margin, 2*margin))}
	macro := op.Record(gtx.Ops)
	dims := a.toolbar.Layout(tgtx, a.ctrl)
	call := macro.Stop()

	pos := placeToolbar(selWin, dims.Size, gtx.Constraints.Max, margin)
	st := op.Offset(pos).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
	// Popovers (colour picker, font sizes) draw above everything else.
	a.toolbar.LayoutPopover(gtx, a.ctrl, pos)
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
