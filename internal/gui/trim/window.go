package trim

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"time"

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
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/ui"
	"github.com/Oppossome/goshot/internal/platform/record"
)

// WindowTitle identifies the trim window.
const WindowTitle = "goshot trim"

// Options describes the recording to trim.
type Options struct {
	Path     string
	Duration time.Duration
	// Size is the video's pixel size (for the preview aspect ratio).
	Size image.Point
	FPS  int
}

// Show opens the trim window and blocks until it closes. ok is true when
// the user chose "Save trimmed" with a changed range.
func Show(ctx context.Context, opts Options) (r Range, ok bool, err error) {
	if opts.Duration <= 0 || opts.Size.X <= 0 || opts.Size.Y <= 0 {
		return Range{}, false, fmt.Errorf("trim: invalid video %+v", opts)
	}
	if opts.FPS <= 0 {
		opts.FPS = 30
	}
	w := new(app.Window)
	w.Option(app.Title(WindowTitle), app.Size(900, 640), app.MinSize(560, 420))
	stop := context.AfterFunc(ctx, w.Invalidate)
	defer stop()

	t := newTrimUI(ctx, opts, w.Invalidate)
	defer t.player.Stop()
	var (
		ops     op.Ops
		closing bool
	)
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if e.Err != nil {
				return Range{}, false, fmt.Errorf("trim window: %w", e.Err)
			}
			return t.rng, t.saved && t.rng.Changed(), nil
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			done := t.layout(gtx)
			e.Frame(gtx.Ops)
			if (done || ctx.Err() != nil) && !closing {
				closing = true
				w.Perform(system.ActionClose)
			}
		}
	}
}

// decodeSize is the preview resolution: the video scaled to fit 960x540,
// with even dimensions.
func decodeSize(video image.Point) image.Point {
	scale := min(1, min(960/float64(video.X), 540/float64(video.Y)))
	w, h := int(float64(video.X)*scale), int(float64(video.Y)*scale)
	return image.Pt(max(2, w-w%2), max(2, h-h%2))
}

type dragTarget int

const (
	dragNone dragTarget = iota
	dragIn
	dragOut
	dragPlayhead
)

var (
	icPlay  = mustIcon(icons.AVPlayArrow)
	icPause = mustIcon(icons.AVPause)

	windowBg   = color.NRGBA{R: 0x16, G: 0x17, B: 0x1a, A: 0xff}
	stripBg    = color.NRGBA{R: 0x2a, G: 0x2d, B: 0x33, A: 0xff}
	cutShade   = color.NRGBA{A: 0xb0}
	handleCol  = color.NRGBA{R: 0xff, G: 0xd6, B: 0x0a, A: 0xff}
	playheadCo = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(fmt.Sprintf("load icon: %v", err))
	}
	return ic
}

type trimUI struct {
	opts   Options
	th     *material.Theme
	rng    Range
	player *player

	strip     []paint.ImageOp
	stripDone chan []image.Image

	playBtn, saveBtn, cancelBtn widget.Clickable
	timelineTag                 int
	drag                        dragTarget
	saved                       bool
}

func newTrimUI(ctx context.Context, opts Options, invalidate func()) *trimUI {
	t := &trimUI{
		opts:      opts,
		th:        ui.NewTheme(),
		rng:       NewRange(opts.Duration),
		player:    newPlayer(opts.Path, decodeSize(opts.Size), opts.FPS, invalidate),
		stripDone: make(chan []image.Image, 1),
	}
	t.player.Show(0)
	go func() {
		frames, err := record.Filmstrip(ctx, opts.Path, opts.Duration, 14, 72)
		if err != nil {
			slog.Warn("trim filmstrip", "err", err)
		}
		t.stripDone <- frames
		invalidate()
	}()
	return t
}

func (t *trimUI) togglePlay() {
	if _, _, playing := t.player.state(); playing {
		t.player.Stop()
		t.player.Show(t.rng.Playhead)
		return
	}
	from := t.rng.Playhead
	if from >= t.rng.Out-time.Second/time.Duration(t.opts.FPS) {
		from = t.rng.In // at the end: replay the kept range
	}
	t.rng = t.rng.Seek(from)
	t.player.Play(from, t.rng.Out)
}

// seek moves the playhead (stopping playback) and shows that frame.
func (t *trimUI) seek(r Range) {
	t.rng = r
	t.player.Stop()
	t.player.Show(t.rng.Playhead)
}

// layout draws a frame and reports whether the window should close.
func (t *trimUI) layout(gtx layout.Context) bool {
	select {
	case frames := <-t.stripDone:
		for _, f := range frames {
			t.strip = append(t.strip, paint.NewImageOp(f))
		}
	default:
	}
	if t.handleKeys(gtx) || t.cancelBtn.Clicked(gtx) {
		return true
	}
	if t.saveBtn.Clicked(gtx) && t.rng.Changed() {
		t.saved = true
		return true
	}
	if t.playBtn.Clicked(gtx) {
		t.togglePlay()
	}
	if _, pos, playing := t.player.state(); playing {
		t.rng.Playhead = pos
	}

	paint.FillShape(gtx.Ops, windowBg, clip.Rect{Max: gtx.Constraints.Max}.Op())
	layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, t.layoutPreview),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(12), Bottom: unit.Dp(8)}.Layout(gtx, t.layoutTransport)
			}),
			layout.Rigid(t.layoutTimeline),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(14)}.Layout(gtx, t.layoutFooter)
			}),
		)
	})
	return false
}

func (t *trimUI) handleKeys(gtx layout.Context) (cancel bool) {
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, t)
	area.Pop()
	if !gtx.Focused(t) {
		gtx.Execute(key.FocusCmd{Tag: t})
	}
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: t},
			key.Filter{Focus: t, Name: key.NameSpace},
			key.Filter{Focus: t, Name: key.NameLeftArrow, Optional: key.ModShift},
			key.Filter{Focus: t, Name: key.NameRightArrow, Optional: key.ModShift},
			key.Filter{Focus: t, Name: "I"},
			key.Filter{Focus: t, Name: "O"},
			key.Filter{Focus: t, Name: key.NameReturn},
			key.Filter{Focus: t, Name: key.NameEscape},
		)
		if !ok {
			return false
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		step := 1
		if ke.Modifiers.Contain(key.ModShift) {
			step = t.opts.FPS // a second
		}
		switch ke.Name {
		case key.NameSpace:
			t.togglePlay()
		case key.NameLeftArrow:
			t.seek(t.rng.Step(-step, t.opts.FPS))
		case key.NameRightArrow:
			t.seek(t.rng.Step(step, t.opts.FPS))
		case "I":
			t.seek(t.rng.SetIn(t.rng.Playhead))
		case "O":
			t.seek(t.rng.SetOut(t.rng.Playhead))
		case key.NameReturn:
			if t.rng.Changed() {
				t.saved = true
				return true
			}
		case key.NameEscape:
			return true
		}
	}
}

func (t *trimUI) layoutPreview(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	frame, _, _ := t.player.state()
	if frame == nil {
		return layout.Dimensions{Size: size}
	}
	fs := frame.Rect.Size()
	scale := min(float32(size.X)/float32(fs.X), float32(size.Y)/float32(fs.Y))
	w, h := float32(fs.X)*scale, float32(fs.Y)*scale
	off := f32.Pt((float32(size.X)-w)/2, (float32(size.Y)-h)/2)
	cl := clip.Rect{Max: size}.Push(gtx.Ops)
	st := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(off)).Push(gtx.Ops)
	paint.NewImageOp(frame).Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	cl.Pop()
	return layout.Dimensions{Size: size}
}

func (t *trimUI) layoutTransport(gtx layout.Context) layout.Dimensions {
	_, _, playing := t.player.state()
	ic := icPlay
	if playing {
		ic = icPause
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(time.Second / 30)})
	}
	label := fmt.Sprintf("%s / %s    kept %s (%s – %s)",
		clock(t.rng.Playhead), clock(t.rng.Duration), clock(t.rng.Kept()), clock(t.rng.In), clock(t.rng.Out))
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			size := gtx.Dp(40)
			gtx.Constraints = layout.Exact(image.Pt(size, size))
			return t.playBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				ui.FillRRect(gtx.Ops, image.Rectangle{Max: image.Pt(size, size)}, size/2, ui.Accent)
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					s := gtx.Dp(24)
					gtx.Constraints = layout.Exact(image.Pt(s, s))
					return ic.Layout(gtx, ui.Text)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			l := material.Label(t.th, unit.Sp(14), label)
			l.Color = ui.Text
			return layout.Inset{Left: unit.Dp(12)}.Layout(gtx, l.Layout)
		}),
	)
}

// layoutTimeline draws the filmstrip, the cut-away parts dimmed, the in and
// out handles and the playhead, and handles dragging them.
func (t *trimUI) layoutTimeline(gtx layout.Context) layout.Dimensions {
	h := gtx.Dp(72)
	w := gtx.Constraints.Max.X
	tl := timeline{duration: t.rng.Duration, width: w}
	t.handleTimeline(gtx, tl, image.Pt(w, h))

	r := image.Rectangle{Max: image.Pt(w, h)}
	radius := gtx.Dp(6)
	cl := clip.UniformRRect(r, radius).Push(gtx.Ops)
	ui.FillRect(gtx.Ops, r, stripBg)
	if n := len(t.strip); n > 0 {
		cell := float32(w) / float32(n)
		for i, img := range t.strip {
			sz := img.Size()
			scale := max(cell/float32(sz.X), float32(h)/float32(sz.Y))
			x0 := int(float32(i) * cell)
			c := clip.Rect(image.Rect(x0, 0, int(float32(i+1)*cell), h)).Push(gtx.Ops)
			st := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(f32.Pt(float32(x0), 0))).Push(gtx.Ops)
			img.Add(gtx.Ops)
			paint.PaintOp{}.Add(gtx.Ops)
			st.Pop()
			c.Pop()
		}
	}
	inX, outX := tl.x(t.rng.In), tl.x(t.rng.Out)
	ui.FillRect(gtx.Ops, image.Rect(0, 0, inX, h), cutShade)
	ui.FillRect(gtx.Ops, image.Rect(outX, 0, w, h), cutShade)
	cl.Pop()

	// Kept range frame and handles.
	bw := max(2, gtx.Dp(3))
	ui.StrokeRect(gtx.Ops, image.Rect(inX, 0, outX, h), bw, handleCol)
	hw := gtx.Dp(10)
	ui.FillRRect(gtx.Ops, image.Rect(inX-hw/2, 0, inX+hw/2, h), gtx.Dp(3), handleCol)
	ui.FillRRect(gtx.Ops, image.Rect(outX-hw/2, 0, outX+hw/2, h), gtx.Dp(3), handleCol)

	px := tl.x(t.rng.Playhead)
	ui.FillRect(gtx.Ops, image.Rect(px-max(1, gtx.Dp(1)), -gtx.Dp(4), px+max(1, gtx.Dp(1)), h+gtx.Dp(4)), playheadCo)
	return layout.Dimensions{Size: r.Max}
}

func (t *trimUI) handleTimeline(gtx layout.Context, tl timeline, size image.Point) {
	area := clip.Rect{Max: size}.Push(gtx.Ops)
	event.Op(gtx.Ops, &t.timelineTag)
	pointer.CursorPointer.Add(gtx.Ops)
	area.Pop()
	grab := gtx.Dp(12)
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: &t.timelineTag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		x := int(pe.Position.X)
		at := tl.time(x)
		switch pe.Kind {
		case pointer.Press:
			switch {
			case abs(x-tl.x(t.rng.In)) <= grab:
				t.drag = dragIn
			case abs(x-tl.x(t.rng.Out)) <= grab:
				t.drag = dragOut
			default:
				t.drag = dragPlayhead
			}
			fallthrough
		case pointer.Drag:
			switch t.drag {
			case dragIn:
				t.seek(t.rng.SetIn(at))
			case dragOut:
				t.seek(t.rng.SetOut(at))
			case dragPlayhead:
				t.seek(t.rng.Seek(at))
			}
		case pointer.Release, pointer.Cancel:
			t.drag = dragNone
		}
	}
}

func (t *trimUI) layoutFooter(gtx layout.Context) layout.Dimensions {
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			l := material.Caption(t.th, "Drag the yellow handles or press I / O at the playhead · Space play · ← → frame (Shift: second)")
			l.Color = ui.TextMuted
			return l.Layout(gtx)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			b := material.Button(t.th, &t.cancelBtn, "Cancel")
			b.Background = stripBg
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, b.Layout)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if !t.rng.Changed() {
				gtx = gtx.Disabled()
			}
			return material.Button(t.th, &t.saveBtn, "Save trimmed").Layout(gtx)
		}),
	)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// clock renders d as M:SS.t.
func clock(d time.Duration) string {
	tenths := int(d.Round(100*time.Millisecond) / (100 * time.Millisecond))
	return fmt.Sprintf("%d:%02d.%d", tenths/600, tenths/10%60, tenths%10)
}
