package overlay

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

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
	// CopyOnly copies to the clipboard (Ctrl+C).
	CopyOnly
	// SaveOnly saves to a file (Ctrl+S).
	SaveOnly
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
	w := new(app.Window)
	w.Option(app.Title(WindowTitle), app.Fullscreen.Option(), app.Decorated(false))
	stop := context.AfterFunc(ctx, w.Invalidate)
	defer stop()

	o := newOverlayUI(in)
	var (
		ops     op.Ops
		closing bool
		resErr  = ErrCancelled
	)
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if e.Err != nil {
				return Result{}, fmt.Errorf("overlay window: %w", e.Err)
			}
			if resErr != nil {
				return Result{}, resErr
			}
			return o.result, nil
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			outcome := o.layout(gtx)
			e.Frame(gtx.Ops)
			if closing {
				continue
			}
			switch {
			case ctx.Err() != nil:
				resErr = ctx.Err()
			case outcome == outcomeFinished:
				resErr = o.resultErr
			case outcome == outcomeCancelled:
			default:
				continue
			}
			closing = true
			w.Perform(system.ActionClose)
		}
	}
}

type outcome int

const (
	outcomePending outcome = iota
	outcomeFinished
	outcomeCancelled
)

type overlayUI struct {
	model     *Model
	imgSize   image.Point
	img       paint.ImageOp
	imgPixels *image.RGBA
	loupeImg  paint.ImageOp
	th        *material.Theme
	focused   bool

	bar        modeBar
	annotation annotationState
	result     Result
	resultErr  error
}

func newOverlayUI(in Input) *overlayUI {
	loupe := paint.NewImageOp(in.Image)
	loupe.Filter = paint.FilterNearest
	return &overlayUI{
		model:     NewModel(in.Image.Rect, in.Windows),
		bar:       newModeBar(in),
		imgSize:   in.Image.Rect.Size(),
		img:       paint.NewImageOp(in.Image),
		imgPixels: in.Image,
		loupeImg:  loupe,
		th:        ui.NewTheme(),
	}
}

// view maps between window pixels and image pixels. They are usually equal,
// but the window may differ in size (scaling, multi-monitor composites).
type view struct {
	sx, sy float32
}

func (v view) toImage(p f32.Point) image.Point {
	return image.Pt(int(p.X/v.sx), int(p.Y/v.sy))
}

func (v view) toWindow(r image.Rectangle) image.Rectangle {
	return image.Rect(
		int(float32(r.Min.X)*v.sx+0.5), int(float32(r.Min.Y)*v.sy+0.5),
		int(float32(r.Max.X)*v.sx+0.5), int(float32(r.Max.Y)*v.sy+0.5))
}

func (o *overlayUI) layout(gtx layout.Context) outcome {
	size := gtx.Constraints.Max
	full := image.Rectangle{Max: size}
	v := view{sx: float32(size.X) / float32(o.imgSize.X), sy: float32(size.Y) / float32(o.imgSize.Y)}

	if o.annotation.active {
		return o.layoutAnnotating(gtx, v)
	}
	o.bar.update(gtx)
	switch o.handleInput(gtx, full, v) {
	case outcomeCancelled:
		return outcomeCancelled
	case outcomeFinished: // a selection was made
		sel, _ := o.model.Done()
		if o.bar.mode != ModeScreenshot {
			o.result = Result{Rect: sel, Mode: o.bar.mode, Audio: o.bar.audio}
			return outcomeFinished
		}
		// Annotate it from the next frame.
		o.startAnnotating(sel)
		gtx.Execute(op.InvalidateCmd{})
		return outcomePending
	}

	// Frozen screenshot.
	st := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(v.sx, v.sy))).Push(gtx.Ops)
	o.img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()

	border := max(1, gtx.Dp(1.5))
	cursor, haveCursor := o.model.Cursor()
	r, isDrag, ok := o.model.Highlight()
	if ok {
		wr := v.toWindow(r)
		ui.DimOutside(gtx.Ops, full, wr, ui.Dim)
		ui.StrokeRect(gtx.Ops, wr, border, ui.Accent)
		o.sizeBadge(gtx, wr, r.Size(), size)
		if !isDrag && haveCursor {
			o.crosshair(gtx, v, cursor, size)
		}
	} else {
		ui.FillRect(gtx.Ops, full, ui.Dim)
		if haveCursor {
			o.crosshair(gtx, v, cursor, size)
		}
	}
	if haveCursor {
		o.loupe(gtx, v, cursor, size)
	}
	// The bar hides while dragging so it does not cover the selection.
	if !isDrag {
		o.bar.layout(gtx, o.th)
	}
	return outcomePending
}

func (o *overlayUI) handleInput(gtx layout.Context, full image.Rectangle, v view) outcome {
	area := clip.Rect(full).Push(gtx.Ops)
	event.Op(gtx.Ops, o)
	pointer.CursorCrosshair.Add(gtx.Ops)
	area.Pop()
	if !o.focused {
		gtx.Execute(key.FocusCmd{Tag: o})
		o.focused = true
	}

	filters := append([]event.Filter{
		pointer.Filter{Target: o, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Move | pointer.Cancel},
		key.FocusFilter{Target: o}, // required for o to keep keyboard focus
		key.Filter{Focus: o, Name: key.NameEscape},
		key.Filter{Focus: o, Name: key.NameReturn},
		key.Filter{Focus: o, Name: key.NameEnter},
	}, modeBarKeyFilters(o)...)
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return outcomePending
		}
		switch e := ev.(type) {
		case pointer.Event:
			p := v.toImage(e.Position)
			switch e.Kind {
			case pointer.Press:
				if e.Buttons.Contain(pointer.ButtonSecondary) {
					return outcomeCancelled
				}
				if e.Buttons.Contain(pointer.ButtonPrimary) {
					o.model.Press(p)
				}
			case pointer.Drag:
				o.model.Drag(p)
			case pointer.Release:
				if o.model.Release(p) {
					return outcomeFinished
				}
			case pointer.Move:
				o.model.Move(p)
			}
		case key.Event:
			if e.State != key.Press {
				continue
			}
			switch e.Name {
			case key.NameEscape:
				return outcomeCancelled
			case key.NameReturn, key.NameEnter:
				o.model.Confirm()
				return outcomeFinished
			default:
				o.bar.handleKey(e.Name)
			}
		}
	}
}

var crosshairColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x50}

func (o *overlayUI) crosshair(gtx layout.Context, v view, cursor image.Point, size image.Point) {
	c := v.toWindow(image.Rectangle{Min: cursor, Max: cursor.Add(image.Pt(1, 1))})
	cx, cy := (c.Min.X+c.Max.X)/2, (c.Min.Y+c.Max.Y)/2
	ui.FillRect(gtx.Ops, image.Rect(0, cy, size.X, cy+1), crosshairColor)
	ui.FillRect(gtx.Ops, image.Rect(cx, 0, cx+1, size.Y), crosshairColor)
}

// sizeBadge shows the selection size in image pixels below the selection,
// or inside it when there is no room.
func (o *overlayUI) sizeBadge(gtx layout.Context, sel image.Rectangle, imgSize, winSize image.Point) {
	text := fmt.Sprintf("%d × %d", imgSize.X, imgSize.Y)
	gap := gtx.Dp(6)
	drawBadge(gtx, o.th, text, func(badge image.Point) image.Point {
		p := image.Pt(sel.Min.X, sel.Max.Y+gap)
		if p.Y+badge.Y > winSize.Y {
			p.Y = sel.Max.Y - gap - badge.Y
		}
		p.X = max(0, min(p.X, winSize.X-badge.X))
		return p
	})
}

const (
	loupeDp     = 128
	loupePixels = 17 // image pixels across the loupe; odd so the cursor pixel is centred
)

func (o *overlayUI) loupe(gtx layout.Context, v view, cursor, winSize image.Point) {
	side := gtx.Dp(loupeDp)
	offset := gtx.Dp(24)
	cw := v.toWindow(image.Rectangle{Min: cursor, Max: cursor})
	pos := cw.Min.Add(image.Pt(offset, offset))
	if pos.X+side > winSize.X {
		pos.X = cw.Min.X - offset - side
	}
	if pos.Y+side+gtx.Dp(32) > winSize.Y {
		pos.Y = cw.Min.Y - offset - side - gtx.Dp(32)
	}
	box := image.Rectangle{Min: pos, Max: pos.Add(image.Pt(side, side))}
	zoom := float32(side) / loupePixels
	center := f32.Pt(float32(box.Min.X+box.Max.X)/2, float32(box.Min.Y+box.Max.Y)/2)

	radius := gtx.Dp(8)
	cl := clip.UniformRRect(box, radius).Push(gtx.Ops)
	ui.FillRect(gtx.Ops, box, color.NRGBA{A: 0xff})
	aff := f32.Affine2D{}.
		Offset(f32.Pt(-float32(cursor.X)-0.5, -float32(cursor.Y)-0.5)).
		Scale(f32.Point{}, f32.Pt(zoom, zoom)).
		Offset(center)
	st := op.Affine(aff).Push(gtx.Ops)
	o.loupeImg.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	half := int(zoom / 2)
	cell := image.Rect(int(center.X)-half, int(center.Y)-half, int(center.X)+half+1, int(center.Y)+half+1)
	ui.StrokeRect(gtx.Ops, cell, max(1, gtx.Dp(1)), ui.Accent)
	cl.Pop()
	paint.FillShape(gtx.Ops, ui.Text, clip.Stroke{Path: clip.UniformRRect(box, radius).Path(gtx.Ops), Width: float32(gtx.Dp(1.5))}.Op())

	px := o.imgPixels.RGBAAt(cursor.X, cursor.Y)
	label := fmt.Sprintf("%d, %d  #%02X%02X%02X", cursor.X, cursor.Y, px.R, px.G, px.B)
	drawBadge(gtx, o.th, label, func(badge image.Point) image.Point {
		return image.Pt(box.Min.X+(side-badge.X)/2, box.Max.Y+gtx.Dp(6))
	})
}

// drawBadge draws text on a dark rounded background; place receives the
// badge size and returns its top-left corner.
func drawBadge(gtx layout.Context, th *material.Theme, text string, place func(size image.Point) image.Point) {
	pad := image.Pt(gtx.Dp(8), gtx.Dp(4))
	macro := op.Record(gtx.Ops)
	lbl := material.Label(th, unit.Sp(12), text)
	lbl.Color = ui.Text
	lgtx := gtx
	lgtx.Constraints.Min = image.Point{}
	dims := lbl.Layout(lgtx)
	call := macro.Stop()

	size := dims.Size.Add(pad.Mul(2))
	pos := place(size)
	ui.FillRRect(gtx.Ops, image.Rectangle{Min: pos, Max: pos.Add(size)}, gtx.Dp(4), ui.Panel)
	st := op.Offset(pos.Add(pad)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
}
