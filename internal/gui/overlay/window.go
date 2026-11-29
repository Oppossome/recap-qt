package overlay

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"time"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// ErrCancelled is returned when the user dismisses the overlay.
var ErrCancelled = errors.New("selection cancelled")

// WindowTitle identifies the overlay window (e.g. for compositor rules).
const WindowTitle = "goshot selection"

// Input is the frozen screen and the windows that can be snapped to.
type Input struct {
	Image *image.RGBA
	// Windows are snappable window rectangles in image pixels, topmost first.
	Windows []image.Rectangle
	// Mode is the initially selected mode; the mode bar changes it.
	Mode Mode
	// Audio is the initial choice of recording audio sources.
	Audio AudioChoice
	// SystemAudioAvailable enables the system audio toggle.
	SystemAudioAvailable bool
}

// Action is how the user finished an annotated capture.
type Action int

// Capture actions.
const (
	// Commit saves, copies and shows the Quick Access popup (Enter / ✓).
	Commit Action = iota
	// PinOnly pins the capture without saving or copying (Ctrl+P).
	PinOnly
)

// Result is a finished capture.
type Result struct {
	// Mode is the mode the user captured with. Only ModeScreenshot
	// annotates; for the other modes Image is nil.
	Mode Mode
	// Audio is the recording audio choice (ModeRecord).
	Audio AudioChoice
	// Image is the selected area with annotations rendered.
	Image *image.RGBA
	// Rect is the selection in image pixels.
	Rect   image.Rectangle
	Action Action
}

// Capture shows the fullscreen overlay: the user selects an area or window,
// annotates it in place and commits. It blocks until then or until the user
// cancels (ErrCancelled).
func Capture(ctx context.Context, in Input) (Result, error) {
	if in.Image == nil || in.Image.Rect.Empty() {
		return Result{}, errors.New("overlay: empty image")
	}
	o := newOverlayUI(in)
	ui.Invoke(o.build)
	o.win.Wait(ctx)
	switch {
	case ctx.Err() != nil:
		return Result{}, ctx.Err()
	case o.ended != outcomeFinished:
		return Result{}, ErrCancelled
	case o.resultErr != nil:
		return Result{}, o.resultErr
	default:
		return o.result, nil
	}
}

type outcome int

const (
	outcomePending outcome = iota
	outcomeFinished
	outcomeCancelled
)

// overlayUI is the capture screen. Its input methods take window
// coordinates and return what happened, so they can be tested without a
// display; the GTK widgets (nil in tests) only forward events to them.
type overlayUI struct {
	model     *Model
	imgPixels *image.RGBA
	winSize   image.Point

	bar        modeBar
	annotation annotationState
	result     Result
	resultErr  error
	ended      outcome

	win     *ui.Window
	overlay *gtk.Overlay
	canvas  *gtk.DrawingArea
	imgSurf *cairo.Surface
	// loupePat samples imgSurf pixel-exact for the loupe; made once, as the
	// loupe redraws on every pointer motion.
	loupePat *cairo.Pattern
	barBox   *gtk.Box
}

func newOverlayUI(in Input) *overlayUI {
	o := &overlayUI{
		model:     NewModel(in.Image.Rect, in.Windows),
		bar:       newModeBar(in),
		imgPixels: in.Image,
		annotation: annotationState{
			resizing: -1,
		},
	}
	o.resize(in.Image.Rect.Dx(), in.Image.Rect.Dy())
	return o
}

// view maps between window pixels and image pixels. They are usually equal,
// but the window may differ in size (scaling, multi-monitor composites).
type view struct {
	sx, sy float64
}

func (v view) toImage(x, y float64) image.Point {
	return image.Pt(int(x/v.sx), int(y/v.sy))
}

func (v view) toWindow(r image.Rectangle) image.Rectangle {
	return image.Rect(
		int(float64(r.Min.X)*v.sx+0.5), int(float64(r.Min.Y)*v.sy+0.5),
		int(float64(r.Max.X)*v.sx+0.5), int(float64(r.Max.Y)*v.sy+0.5))
}

func (o *overlayUI) view() view {
	img := o.imgPixels.Rect.Size()
	return view{sx: float64(o.winSize.X) / float64(img.X), sy: float64(o.winSize.Y) / float64(img.Y)}
}

// resize records the window size in logical pixels.
func (o *overlayUI) resize(w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	o.winSize = image.Pt(w, h)
	if o.annotation.active {
		o.annotation.ctrl.SetTolerance(6 / o.viewport().Scale)
	}
}

// --- Input -----------------------------------------------------------------

// motion handles pointer movement without a button held.
func (o *overlayUI) motion(x, y float64) {
	if !o.annotation.active {
		o.model.Move(o.view().toImage(x, y))
	}
}

// secondaryPress handles a right-click: it cancels while selecting.
func (o *overlayUI) secondaryPress() outcome {
	if o.annotation.active {
		return outcomePending
	}
	return outcomeCancelled
}

// press handles a primary button press at (x, y).
func (o *overlayUI) press(x, y float64, now time.Time) outcome {
	if o.annotation.active {
		o.annotationPress(x, y, now)
		return outcomePending
	}
	o.model.Press(o.view().toImage(x, y))
	return outcomePending
}

// drag handles pointer movement with the primary button held.
func (o *overlayUI) drag(x, y float64, shift bool) {
	if o.annotation.active {
		o.annotationDrag(x, y, shift)
		return
	}
	o.model.Drag(o.view().toImage(x, y))
}

// release handles the primary button's release.
func (o *overlayUI) release(x, y float64, shift bool) outcome {
	if o.annotation.active {
		o.annotationRelease(x, y, shift)
		return outcomePending
	}
	if o.model.Release(o.view().toImage(x, y)) {
		return o.selected()
	}
	return outcomePending
}

// cancelPointer handles a pointer grab taken away mid-gesture.
func (o *overlayUI) cancelPointer() {
	if o.annotation.active {
		o.annotationCancel()
	}
}

// key handles a key press.
func (o *overlayUI) key(k ui.Key) outcome {
	if o.annotation.active {
		return o.annotationKey(k)
	}
	switch {
	case k.Val == gdk.KEY_Escape:
		return outcomeCancelled
	case k.IsEnter():
		if !o.model.Confirm() {
			return outcomePending
		}
		return o.selected()
	default:
		o.bar.handleKey(k)
		o.bar.sync()
		return outcomePending
	}
}

// selected finishes for Text and Record, and starts annotating for
// Screenshot.
func (o *overlayUI) selected() outcome {
	sel, _ := o.model.Done()
	if o.bar.mode != ModeScreenshot {
		o.result = Result{Rect: sel, Mode: o.bar.mode, Audio: o.bar.audio}
		return outcomeFinished
	}
	o.startAnnotating(sel)
	return outcomePending
}

// --- GTK -------------------------------------------------------------------

// build creates the overlay window. It must run on the main thread.
func (o *overlayUI) build() {
	o.win = ui.NewWindow(ui.WindowOptions{Title: WindowTitle, Undecorated: true})
	if ui.LayerShellSupported() {
		ui.MakeLayer(o.win.Window, ui.LayerOptions{
			Namespace:     "goshot-capture",
			Anchor:        ui.AllEdges,
			Keyboard:      ui.KeyboardExclusive,
			ExclusiveZone: -1,
		})
	} else {
		o.win.Fullscreen()
	}
	o.imgSurf = ui.Surface(o.imgPixels)
	o.loupePat = ui.SurfacePattern(o.imgSurf, cairo.FilterNearest)

	o.canvas = gtk.NewDrawingArea()
	o.canvas.SetFocusable(true)
	o.canvas.SetHExpand(true)
	o.canvas.SetVExpand(true)
	o.canvas.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) { o.draw(cr, w, h) })
	o.canvas.ConnectResize(func(w, h int) {
		o.resize(w, h)
		o.sync()
	})
	o.connectPointer()

	o.overlay = gtk.NewOverlay()
	o.overlay.SetChild(o.canvas)
	o.overlay.ConnectGetChildPosition(o.childPosition)
	o.barBox = o.bar.build(o.sync)
	o.overlay.AddOverlay(o.barBox)
	o.win.SetChild(o.overlay)

	ui.OnKey(&o.win.Widget, false, func(k ui.Key) bool {
		o.after(o.key(k))
		return true
	})
	o.win.OnClose(o.annotationDestroy)
	o.sync()
	o.win.Present()
	o.canvas.GrabFocus()
}

func (o *overlayUI) connectPointer() {
	motion := gtk.NewEventControllerMotion()
	motion.ConnectMotion(func(x, y float64) {
		o.motion(x, y)
		o.updateCursor(x, y)
		if !o.annotation.active {
			o.canvas.QueueDraw()
		}
	})
	o.canvas.AddController(motion)

	right := gtk.NewGestureClick()
	right.SetButton(gdk.BUTTON_SECONDARY)
	right.ConnectPressed(func(int, float64, float64) { o.after(o.secondaryPress()) })
	o.canvas.AddController(right)

	drag := gtk.NewGestureDrag()
	drag.SetButton(gdk.BUTTON_PRIMARY)
	shift := func() bool { return drag.CurrentEventState()&gdk.ShiftMask != 0 }
	dragPos := func(dx, dy float64) (float64, float64) {
		x, y, _ := drag.StartPoint()
		return x + dx, y + dy
	}
	drag.ConnectDragBegin(func(x, y float64) {
		o.canvas.GrabFocus()
		o.after(o.press(x, y, time.Now()))
	})
	drag.ConnectDragUpdate(func(dx, dy float64) {
		x, y := dragPos(dx, dy)
		o.drag(x, y, shift())
		o.updateCursor(x, y)
		o.dragged()
	})
	drag.ConnectDragEnd(func(dx, dy float64) {
		x, y := dragPos(dx, dy)
		o.after(o.release(x, y, shift()))
	})
	drag.ConnectCancel(func(*gdk.EventSequence) {
		o.cancelPointer()
		o.after(outcomePending)
	})
	o.canvas.AddController(drag)
}

// after closes the window once the capture ended, and otherwise brings
// the widgets in line with the state.
func (o *overlayUI) after(res outcome) {
	if res != outcomePending && o.ended == outcomePending {
		o.ended = res
		o.win.Close()
		return
	}
	o.sync()
}

// sync redraws the canvas and updates the widgets over it.
func (o *overlayUI) sync() {
	if o.win == nil {
		return
	}
	o.annotationSync()
	o.dragged()
}

// dragged is the cheap part of sync, run on every drag event: only the
// canvas and the positions of the widgets over it change while dragging.
func (o *overlayUI) dragged() {
	_, isDrag, _ := o.model.Highlight()
	// The bar hides while dragging so it does not cover the selection.
	o.barBox.SetVisible(!o.annotation.active && !isDrag)
	o.annotationLayout()
	o.canvas.QueueDraw()
}

// updateCursor shows the cursor for what a press at (x, y) would do.
func (o *overlayUI) updateCursor(x, y float64) {
	name := "crosshair"
	if o.annotation.active {
		name = o.annotationCursor(x, y)
	}
	o.canvas.SetCursor(ui.Cursor(name))
}

// --- Drawing ---------------------------------------------------------------

func (o *overlayUI) draw(cr *cairo.Context, w, h int) {
	o.resize(w, h)
	if o.annotation.active {
		o.drawAnnotating(cr)
		return
	}
	o.drawSelecting(cr)
}

// drawFrozen paints the frozen screen scaled to the window.
func (o *overlayUI) drawFrozen(cr *cairo.Context) {
	v := o.view()
	cr.Save()
	cr.Scale(v.sx, v.sy)
	cr.SetSourceSurface(o.imgSurf, 0, 0)
	cr.Paint()
	cr.Restore()
}

func (o *overlayUI) drawSelecting(cr *cairo.Context) {
	o.drawFrozen(cr)
	v := o.view()
	full := image.Rectangle{Max: o.winSize}
	cursor, haveCursor := o.model.Cursor()
	r, isDrag, ok := o.model.Highlight()
	if ok {
		wr := v.toWindow(r)
		ui.DimOutside(cr, full, wr, ui.Dim)
		ui.StrokeRect(cr, wr, 2, ui.Colors().Accent)
		o.sizeBadge(cr, wr, r.Size())
		if !isDrag && haveCursor {
			o.crosshair(cr, cursor)
		}
	} else {
		ui.FillRect(cr, full, ui.Dim)
		if haveCursor {
			o.crosshair(cr, cursor)
		}
	}
	if haveCursor {
		o.loupe(cr, cursor)
	}
}

var crosshairColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x50}

func (o *overlayUI) crosshair(cr *cairo.Context, cursor image.Point) {
	c := o.view().toWindow(image.Rectangle{Min: cursor, Max: cursor.Add(image.Pt(1, 1))})
	cx, cy := (c.Min.X+c.Max.X)/2, (c.Min.Y+c.Max.Y)/2
	ui.FillRect(cr, image.Rect(0, cy, o.winSize.X, cy+1), crosshairColor)
	ui.FillRect(cr, image.Rect(cx, 0, cx+1, o.winSize.Y), crosshairColor)
}

// sizeBadge shows the selection size in image pixels below the selection,
// or inside it when there is no room.
func (o *overlayUI) sizeBadge(cr *cairo.Context, sel image.Rectangle, imgSize image.Point) {
	const gap = 6
	ui.DrawBadge(cr, fmt.Sprintf("%d × %d", imgSize.X, imgSize.Y), 12, ui.Colors().Bg, func(badge image.Point) image.Point {
		p := image.Pt(sel.Min.X, sel.Max.Y+gap)
		if p.Y+badge.Y > o.winSize.Y {
			p.Y = sel.Max.Y - gap - badge.Y
		}
		p.X = max(0, min(p.X, o.winSize.X-badge.X))
		return p
	})
}

const (
	loupeDp     = 128
	loupePixels = 17 // image pixels across the loupe; odd so the cursor pixel is centred
)

func (o *overlayUI) loupe(cr *cairo.Context, cursor image.Point) {
	const (
		side   = loupeDp
		offset = 24
		radius = 8
	)
	win := o.winSize
	cw := o.view().toWindow(image.Rectangle{Min: cursor, Max: cursor})
	pos := cw.Min.Add(image.Pt(offset, offset))
	if pos.X+side > win.X {
		pos.X = cw.Min.X - offset - side
	}
	if pos.Y+side+32 > win.Y {
		pos.Y = cw.Min.Y - offset - side - 32
	}
	box := image.Rectangle{Min: pos, Max: pos.Add(image.Pt(side, side))}
	zoom := float64(side) / loupePixels
	cx, cy := float64(box.Min.X+box.Max.X)/2, float64(box.Min.Y+box.Max.Y)/2

	cr.Save()
	ui.RRectPath(cr, float64(box.Min.X), float64(box.Min.Y), side, side, radius)
	cr.Clip()
	ui.FillRect(cr, box, color.NRGBA{A: 0xff})
	cr.Save()
	cr.Translate(cx, cy)
	cr.Scale(zoom, zoom)
	cr.Translate(-float64(cursor.X)-0.5, -float64(cursor.Y)-0.5)
	cr.SetSource(o.loupePat)
	cr.Paint()
	cr.Restore()
	half := int(zoom / 2)
	cell := image.Rect(int(cx)-half, int(cy)-half, int(cx)+half+1, int(cy)+half+1)
	ui.StrokeRect(cr, cell, 1, ui.Colors().Accent)
	cr.Restore()
	ui.SetColor(cr, ui.White)
	cr.SetLineWidth(1.5)
	ui.RRectPath(cr, float64(box.Min.X), float64(box.Min.Y), side, side, radius)
	cr.Stroke()

	px := o.imgPixels.RGBAAt(cursor.X, cursor.Y)
	label := fmt.Sprintf("%d, %d  #%02X%02X%02X", cursor.X, cursor.Y, px.R, px.G, px.B)
	ui.DrawBadge(cr, label, 12, ui.Colors().Bg, func(badge image.Point) image.Point {
		return image.Pt(box.Min.X+(side-badge.X)/2, box.Max.Y+6)
	})
}
