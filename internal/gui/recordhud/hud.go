// Package recordhud is the small always-on-top bar shown while recording:
// a countdown, then the timer and Pause/Resume, Restart, Stop and Cancel.
package recordhud

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"sync"
	"time"

	"gioui.org/app"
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
	"github.com/Oppossome/goshot/internal/platform/placement"
	"github.com/Oppossome/goshot/internal/platform/record"
)

// ErrCancelled is returned when the user cancels the recording.
var ErrCancelled = errors.New("recording cancelled")

// Options configures the bar.
type Options struct {
	// Countdown before recording starts; zero starts immediately.
	Countdown time.Duration
	// Stop delivers external stop requests (hotkey, tray, CLI).
	Stop <-chan struct{}
	// Area is the recorded area and Screen the whole desktop, in global
	// pixels. When Area is set and the desktop lets goshot position windows,
	// a frame is drawn around Area and the bar sits beside it. Both stay
	// outside Area so they are not recorded.
	Area, Screen image.Rectangle
	// PixelsPerUnit is how many pixels of Area make one compositor unit,
	// when known (record.PixelsPerUnit). Gio's PxPerDp is used otherwise;
	// on Wayland it rounds fractional scales up to whole numbers, which
	// would put the frame inside Area.
	PixelsPerUnit float64
}

// Run shows the bar, drives ctrl through the recording and blocks until it
// finishes. It returns the recorded file, or ErrCancelled.
func Run(ctx context.Context, ctrl *record.Controller, opts Options) (string, error) {
	w := new(app.Window)
	w.Option(
		app.Title(placement.RecordingTitle),
		app.Size(unit.Dp(barWidthDp), unit.Dp(barHeightDp)),
		app.MinSize(unit.Dp(barWidthDp), unit.Dp(barHeightDp)),
		app.MaxSize(unit.Dp(barWidthDp), unit.Dp(barHeightDp)),
		app.Decorated(false),
		app.TopMost(true),
	)
	stop := context.AfterFunc(ctx, w.Invalidate)
	defer stop()

	frameCtx, closeFrame := context.WithCancel(ctx)
	h := &hud{
		ctx: ctx, ctrl: ctrl, th: ui.NewTheme(), invalidate: w.Invalidate,
		countdownEnd: time.Now().Add(opts.Countdown), counting: opts.Countdown > 0,
		frame: new(frame),
	}
	defer func() {
		closeFrame()
		h.frame.wait()
	}()
	if opts.Stop != nil {
		go func() {
			select {
			case <-opts.Stop:
				h.requestStop()
			case <-ctx.Done():
			}
		}()
	}
	go func() { // redraw on recorder state changes
		for {
			select {
			case <-ctrl.Changes():
				w.Invalidate()
			case <-ctx.Done():
				return
			}
		}
	}()

	var (
		ops     op.Ops
		view    app.ViewEvent
		placed  bool
		closing bool
	)
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			h.wg.Wait()
			if e.Err != nil {
				return "", fmt.Errorf("recording bar: %w", e.Err)
			}
			return h.outcome()
		case app.ViewEvent:
			view = e
		case app.FrameEvent:
			if view != nil && view.Valid() && !placed {
				placed = true
				h.placeWindows(frameCtx, w, view, e.Metric.PxPerDp, opts)
			}
			gtx := app.NewContext(&ops, e)
			done := h.layout(gtx)
			e.Frame(gtx.Ops)
			if ctx.Err() != nil && !h.finished() {
				h.cancel()
			}
			if (done || ctx.Err() != nil) && !closing {
				closing = true
				w.Perform(system.ActionClose)
			}
		}
	}
}

// placeWindows puts the bar beside the recorded area and opens the frame
// around it, or puts the bar at the top centre when there is no area, no
// room outside it, or no way to position windows exactly.
func (h *hud) placeWindows(frameCtx context.Context, w *app.Window, view app.ViewEvent, scale float32, opts Options) {
	if !opts.Area.Empty() && placement.CanPlaceAt() {
		// Layout is in compositor units, which are also the windows' dp:
		// Gio sizes Wayland windows in compositor units (times GNOME's text
		// scaling, normally 1), and on X11 and Windows unit is PxPerDp.
		unit := scale
		if opts.PixelsPerUnit > 0 {
			unit = float32(opts.PixelsPerUnit)
		}
		a := arrange(toDp(opts.Area, unit), toDp(opts.Screen, unit),
			image.Pt(barWidthDp, barHeightDp))
		h.frame.setColour(h.frameColour(h.ctrl.State()))
		h.frame.open(frameCtx, a.frame, unit)
		if a.barBeside {
			w.Option(app.Title(placement.RecordingPartTitle(placement.RecordingBar, a.bar)))
			placeAt(view, toPx(a.bar, unit), "recording bar")
			return
		}
	}
	err := placement.Place(view, placement.TopCenter(int(12*scale)))
	if err != nil && !errors.Is(err, placement.ErrCompositorPlaced) {
		slog.Warn("could not position the recording bar", "err", err)
	}
}

// frameColour shows the recorder state on the frame.
func (h *hud) frameColour(state record.State) color.NRGBA {
	switch {
	case h.counting:
		return frameIdle
	case state == record.StateRecording:
		return recordRed
	case state == record.StatePaused:
		return framePaused
	default:
		return frameIdle
	}
}

// The bar is a single toolbar row: one button plus padding tall, like the
// capture toolbar.
const (
	barWidthDp  = 320
	barHeightDp = ui.ButtonDp + 2*ui.ToolbarPadDp
)

var (
	icPause   = mustIcon(icons.AVPause)
	icResume  = mustIcon(icons.AVPlayArrow)
	icRestart = mustIcon(icons.AVReplay)
	icStop    = mustIcon(icons.AVStop)
	icCancel  = mustIcon(icons.NavigationClose)

	recordRed = color.NRGBA{R: 0xff, G: 0x3b, B: 0x30, A: 0xff}

	framePaused = color.NRGBA{R: 0xff, G: 0xb3, B: 0x00, A: 0xff}
	frameIdle   = color.NRGBA{R: 0xd0, G: 0xd0, B: 0xd0, A: 0xff} // countdown, saving
)

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(fmt.Sprintf("load icon: %v", err))
	}
	return ic
}

type hud struct {
	ctx        context.Context
	ctrl       *record.Controller
	th         *material.Theme
	invalidate func()
	frame      *frame

	countdownEnd time.Time
	counting     bool
	focused      bool

	pauseBtn, restartBtn, stopBtn, cancelBtn, skipBtn widget.Clickable

	wg      sync.WaitGroup
	mu      sync.Mutex
	busy    bool
	path    string
	err     error
	done    bool
	stopReq bool
}

// do runs a recorder operation off the UI goroutine.
func (h *hud) do(op func() error) {
	h.mu.Lock()
	if h.busy || h.done {
		h.mu.Unlock()
		return
	}
	h.busy = true
	h.mu.Unlock()
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		err := op()
		h.mu.Lock()
		h.busy = false
		if err != nil && h.err == nil {
			h.err, h.done = err, true
		}
		h.mu.Unlock()
		h.invalidate()
	}()
}

func (h *hud) start() { h.do(func() error { return h.ctrl.Start(h.ctx) }) }

func (h *hud) togglePause() {
	if h.ctrl.State() == record.StatePaused {
		h.start()
		return
	}
	h.do(h.ctrl.Pause)
}

func (h *hud) restart() { h.do(func() error { return h.ctrl.Restart(h.ctx) }) }

func (h *hud) stop() {
	h.do(func() error {
		path, err := h.ctrl.Stop(h.ctx)
		if err != nil {
			return err
		}
		h.mu.Lock()
		h.path, h.done = path, true
		h.mu.Unlock()
		return nil
	})
}

// requestStop stops from outside the UI (hotkey, CLI); during the
// countdown it cancels instead, since nothing was recorded.
func (h *hud) requestStop() {
	h.mu.Lock()
	h.stopReq = true
	h.mu.Unlock()
	h.invalidate()
}

func (h *hud) cancel() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.done {
		return
	}
	h.ctrl.Cancel()
	h.done = true
}

func (h *hud) finished() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.done
}

func (h *hud) outcome() (string, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch {
	case h.err != nil:
		h.ctrl.Cancel()
		return "", h.err
	case h.path != "":
		return h.path, nil
	default:
		return "", ErrCancelled
	}
}

// layout draws a frame and reports whether the bar should close.
func (h *hud) layout(gtx layout.Context) bool {
	h.mu.Lock()
	stopReq, busy, done := h.stopReq, h.busy, h.done
	h.stopReq = false
	h.mu.Unlock()
	if done && !busy {
		return true
	}

	full := image.Rectangle{Max: gtx.Constraints.Max}
	// Gio windows are opaque, so the window itself is the toolbar panel:
	// the same fill and outline as the capture toolbar, with square corners.
	ui.FillRect(gtx.Ops, full, ui.ToolbarBg)
	ui.StrokeRect(gtx.Ops, full, max(1, gtx.Dp(1)), ui.ToolbarBorder)
	h.frame.setColour(h.frameColour(h.ctrl.State()))

	if h.counting {
		return h.layoutCountdown(gtx, full, stopReq)
	}
	state := h.ctrl.State()
	if stopReq && (state == record.StateRecording || state == record.StatePaused) {
		h.stop()
	}
	if h.pauseBtn.Clicked(gtx) {
		h.togglePause()
	}
	if h.restartBtn.Clicked(gtx) {
		h.restart()
	}
	if h.stopBtn.Clicked(gtx) {
		h.stop()
	}
	if h.cancelBtn.Clicked(gtx) {
		h.cancel()
		return true
	}
	if state == record.StateRecording {
		gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(250 * time.Millisecond)}) // timer
	}
	h.layoutControls(gtx, state, busy)
	return false
}

func (h *hud) layoutCountdown(gtx layout.Context, full image.Rectangle, stopReq bool) bool {
	area := clip.Rect(full).Push(gtx.Ops)
	event.Op(gtx.Ops, h)
	area.Pop()
	if !h.focused {
		gtx.Execute(key.FocusCmd{Tag: h})
		h.focused = true
	}
	for {
		ev, ok := gtx.Event(key.FocusFilter{Target: h}, key.Filter{Focus: h, Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			h.cancel()
			return true
		}
	}
	if stopReq {
		h.cancel()
		return true
	}
	left := h.countdownEnd.Sub(gtx.Now)
	if left <= 0 || h.skipBtn.Clicked(gtx) {
		h.counting = false
		h.start()
		gtx.Execute(op.InvalidateCmd{})
		return false
	}
	gtx.Execute(op.InvalidateCmd{At: gtx.Now.Add(100 * time.Millisecond)})

	gtx.Constraints = layout.Exact(full.Size())
	h.skipBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			secs := int(left.Seconds()) + 1
			label := func(s string, c color.NRGBA) layout.FlexChild {
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Label(h.th, unit.Sp(13), s)
					l.Color = c
					l.MaxLines = 1
					return l.Layout(gtx)
				})
			}
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				label(fmt.Sprintf("Recording in %d…", secs), ui.Text),
				layout.Rigid(ui.Separator),
				label("Click to start · Esc cancels", ui.TextMuted),
			)
		})
	})
	return false
}

func (h *hud) layoutControls(gtx layout.Context, state record.State, busy bool) {
	recording := state == record.StateRecording
	paused := state == record.StatePaused
	finalizing := state == record.StateFinalizing

	status := formatElapsed(h.ctrl.Elapsed())
	switch {
	case finalizing:
		status = "Saving…"
	case paused:
		status += "  paused"
	}
	pauseIcon := icPause
	if paused {
		pauseIcon = icResume
	}
	enabled := (recording || paused) && !busy

	button := func(btn *widget.Clickable, ic *widget.Icon, style ui.IconButtonStyle) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return ui.IconButton(gtx, btn, ic, style)
		})
	}
	// Same row as the capture toolbar: padding, buttons in groups split by
	// separators, and the primary action (Stop, like Commit) filled and last.
	pad := unit.Dp(ui.ToolbarPadDp)
	layout.UniformInset(pad).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return h.layoutStatus(gtx, status, recording)
			}),
			layout.Rigid(ui.Separator),
			button(&h.pauseBtn, pauseIcon, ui.IconButtonStyle{Enabled: enabled}),
			button(&h.restartBtn, icRestart, ui.IconButtonStyle{Enabled: enabled}),
			layout.Rigid(ui.Separator),
			button(&h.cancelBtn, icCancel, ui.IconButtonStyle{Enabled: !finalizing}),
			button(&h.stopBtn, icStop, ui.IconButtonStyle{Active: enabled, Enabled: enabled, Fill: recordRed}),
		)
	})
}

// layoutStatus draws the recording dot and the timer, left aligned and
// vertically centred like a mode bar chip.
func (h *hud) layoutStatus(gtx layout.Context, status string, recording bool) layout.Dimensions {
	gtx.Constraints.Min.Y = 0
	return layout.Inset{Left: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					d := gtx.Dp(10)
					c := recordRed
					if !recording || (gtx.Now.UnixMilli()/500)%2 == 1 {
						c.A = 0x60 // blink while recording, dim otherwise
					}
					paint.FillShape(gtx.Ops, c, clip.Ellipse{Max: image.Pt(d, d)}.Op(gtx.Ops))
					return layout.Dimensions{Size: image.Pt(d, d)}
				}),
				layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Label(h.th, unit.Sp(13), status)
					l.Color = ui.Text
					l.MaxLines = 1
					return l.Layout(gtx)
				}),
			)
		})
	})
}

// formatElapsed renders d as M:SS (or H:MM:SS).
func formatElapsed(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}
