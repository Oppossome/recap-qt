package overlay

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/annotate"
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
	// Base is the selected area without annotations, and Shapes the
	// annotations in its pixels, so they can be edited later.
	Base   *image.RGBA
	Shapes annotate.State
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
// display; the Qt widgets (nil in tests) only forward events to them.
type overlayUI struct {
	model     *Model
	imgPixels *image.RGBA
	winSize   image.Point

	bar        modeBar
	annotation annotationState
	result     Result
	resultErr  error
	ended      outcome

	win    *ui.Window
	frame  *qt.QImage
	barBox *qt.QWidget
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

// key handles a key press.
func (o *overlayUI) key(k ui.Key) outcome {
	if o.annotation.active {
		return o.annotationKey(k)
	}
	switch {
	case k.Code == qt.Key_Escape:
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

// --- Qt --------------------------------------------------------------------

// build creates the overlay window. It must run on the main thread.
func (o *overlayUI) build() {
	o.win = ui.NewWindow(ui.WindowOptions{Title: WindowTitle, Undecorated: true})
	o.win.SetWindowFlags(o.win.WindowFlags() | qt.WindowStaysOnTopHint)
	o.win.SetMouseTracking(true)
	o.win.SetFocusPolicy(qt.StrongFocus)
	o.frame = ui.QImage(o.imgPixels)

	o.win.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p := ui.NewPainter(o.win.QWidget)
		defer p.End()
		o.draw(p, o.win.Width(), o.win.Height())
	})
	o.win.OnResizeEvent(func(super func(*qt.QResizeEvent), ev *qt.QResizeEvent) {
		super(ev)
		o.resize(o.win.Width(), o.win.Height())
		o.sync()
	})
	o.connectPointer()
	ui.OnKey(o.win.QWidget, func(k ui.Key) bool {
		o.after(o.key(k))
		return true
	})
	o.barBox = o.bar.build(o.win.QWidget, o.sync)
	o.sync()
	if ui.LayerShellSupported() {
		ui.MakeLayer(o.win.QWidget, ui.LayerOptions{
			Namespace:     "goshot-capture",
			Anchor:        ui.AllEdges,
			Keyboard:      ui.KeyboardExclusive,
			ExclusiveZone: -1,
		})
		o.win.Show()
	} else {
		o.win.ShowFullScreen()
	}
	o.win.ActivateWindow()
	o.win.SetFocus()
}

func (o *overlayUI) connectPointer() {
	pos := func(ev *qt.QMouseEvent) (float64, float64) {
		p := ev.Position()
		return p.X(), p.Y()
	}
	shift := func(ev *qt.QMouseEvent) bool { return ev.Modifiers()&qt.ShiftModifier != 0 }
	pressed := false
	o.win.OnMousePressEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		x, y := pos(ev)
		switch ev.Button() {
		case qt.RightButton:
			o.after(o.secondaryPress())
		case qt.LeftButton:
			pressed = true
			o.win.SetFocus()
			o.after(o.press(x, y, time.Now()))
		}
	})
	o.win.OnMouseMoveEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		x, y := pos(ev)
		if pressed {
			o.drag(x, y, shift(ev))
			o.updateCursor(x, y)
			o.dragged()
			return
		}
		o.motion(x, y)
		o.updateCursor(x, y)
		if !o.annotation.active {
			o.win.Update()
		}
	})
	o.win.OnMouseReleaseEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if ev.Button() != qt.LeftButton || !pressed {
			return
		}
		pressed = false
		x, y := pos(ev)
		o.after(o.release(x, y, shift(ev)))
	})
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

// sync repaints and updates the widgets over the canvas.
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
	o.bar.place(o.winSize)
	o.annotationLayout()
	o.win.Update()
}

// cursors maps goshot's cursor names to Qt's shapes.
var cursors = map[string]qt.CursorShape{
	"crosshair": qt.CrossCursor, "default": qt.ArrowCursor, "text": qt.IBeamCursor,
	"grab": qt.OpenHandCursor, "grabbing": qt.ClosedHandCursor,
	"nw-resize": qt.SizeFDiagCursor, "se-resize": qt.SizeFDiagCursor,
	"ne-resize": qt.SizeBDiagCursor, "sw-resize": qt.SizeBDiagCursor,
	"n-resize": qt.SizeVerCursor, "s-resize": qt.SizeVerCursor,
	"e-resize": qt.SizeHorCursor, "w-resize": qt.SizeHorCursor,
}

// updateCursor shows the cursor for what a press at (x, y) would do.
func (o *overlayUI) updateCursor(x, y float64) {
	name := "crosshair"
	if o.annotation.active {
		name = o.annotationCursor(x, y)
	}
	ui.SetCursor(o.win.QWidget, cursors[name])
}

// --- Drawing ---------------------------------------------------------------

func (o *overlayUI) draw(p *qt.QPainter, w, h int) {
	o.resize(w, h)
	if o.annotation.active {
		o.drawAnnotating(p)
		return
	}
	o.drawSelecting(p)
}

// drawFrozen paints the frozen screen scaled to the window.
func (o *overlayUI) drawFrozen(p *qt.QPainter) {
	p.DrawImage6(ui.QRect(image.Rectangle{Max: o.winSize}), o.frame)
}

func (o *overlayUI) drawSelecting(p *qt.QPainter) {
	o.drawFrozen(p)
	v := o.view()
	full := image.Rectangle{Max: o.winSize}
	cursor, haveCursor := o.model.Cursor()
	r, isDrag, ok := o.model.Highlight()
	if ok {
		wr := v.toWindow(r)
		ui.DimOutside(p, full, wr, ui.Dim)
		ui.StrokeRect(p, wr, 2, ui.Colors().Accent)
		o.sizeBadge(p, wr, r.Size())
		if !isDrag && haveCursor {
			o.crosshair(p, cursor)
		}
	} else {
		ui.FillRect(p, full, ui.Dim)
		if haveCursor {
			o.crosshair(p, cursor)
		}
	}
	if haveCursor {
		o.loupe(p, cursor)
	}
}

var crosshairColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x50}

func (o *overlayUI) crosshair(p *qt.QPainter, cursor image.Point) {
	c := o.view().toWindow(image.Rectangle{Min: cursor, Max: cursor.Add(image.Pt(1, 1))})
	cx, cy := (c.Min.X+c.Max.X)/2, (c.Min.Y+c.Max.Y)/2
	ui.FillRect(p, image.Rect(0, cy, o.winSize.X, cy+1), crosshairColor)
	ui.FillRect(p, image.Rect(cx, 0, cx+1, o.winSize.Y), crosshairColor)
}

// sizeBadge shows the selection size in image pixels below the selection,
// or inside it when there is no room.
func (o *overlayUI) sizeBadge(p *qt.QPainter, sel image.Rectangle, imgSize image.Point) {
	const gap = 6
	ui.DrawBadge(p, fmt.Sprintf("%d × %d", imgSize.X, imgSize.Y), 12, ui.Colors().Bg, func(badge image.Point) image.Point {
		at := image.Pt(sel.Min.X, sel.Max.Y+gap)
		if at.Y+badge.Y > o.winSize.Y {
			at.Y = sel.Max.Y - gap - badge.Y
		}
		at.X = max(0, min(at.X, o.winSize.X-badge.X))
		return at
	})
}

const (
	loupeDp     = 128
	loupePixels = 17 // image pixels across the loupe; odd so the cursor pixel is centred
)

func (o *overlayUI) loupe(p *qt.QPainter, cursor image.Point) {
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

	ui.ClipRRect(p, box, radius)
	ui.FillRect(p, box, color.NRGBA{A: 0xff})
	// The source square around the cursor, drawn pixel-exact (no smoothing).
	half := float64(loupePixels) / 2
	src := qt.NewQRectF4(float64(cursor.X)+0.5-half, float64(cursor.Y)+0.5-half, loupePixels, loupePixels)
	defer src.Delete()
	dst := qt.NewQRectF4(float64(box.Min.X), float64(box.Min.Y), side, side)
	defer dst.Delete()
	p.DrawImage(dst, o.frame, src)
	cell := int(zoom / 2)
	ui.StrokeRect(p, image.Rect(int(cx)-cell, int(cy)-cell, int(cx)+cell+1, int(cy)+cell+1), 1, ui.Colors().Accent)
	p.Restore()
	pen := qt.NewQPen3(ui.QColor(ui.White))
	defer pen.Delete()
	pen.SetWidthF(1.5)
	p.Save()
	p.SetPenWithPen(pen)
	p.SetBrushWithStyle(qt.NoBrush)
	p.DrawPath(ui.RRectPath(float64(box.Min.X), float64(box.Min.Y), side, side, radius))
	p.Restore()

	px := o.imgPixels.RGBAAt(cursor.X, cursor.Y)
	label := fmt.Sprintf("%d, %d  #%02X%02X%02X", cursor.X, cursor.Y, px.R, px.G, px.B)
	ui.DrawBadge(p, label, 12, ui.Colors().Bg, func(badge image.Point) image.Point {
		return image.Pt(box.Min.X+(side-badge.X)/2, box.Max.Y+6)
	})
}
