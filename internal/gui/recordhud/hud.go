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
	"gioui.org/text"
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

	h := &hud{
		ctx: ctx, ctrl: ctrl, th: ui.NewTheme(), invalidate: w.Invalidate,
		countdownEnd: time.Now().Add(opts.Countdown), counting: opts.Countdown > 0,
	}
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
				if err := placement.Place(view, placement.TopCenter(int(12*e.Metric.PxPerDp))); err != nil &&
					!errors.Is(err, placement.ErrCompositorPlaced) {
					slog.Warn("could not position the recording bar", "err", err)
				}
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

const (
	barWidthDp  = 360
	barHeightDp = 52
)

var (
	icPause   = mustIcon(icons.AVPause)
	icResume  = mustIcon(icons.AVPlayArrow)
	icRestart = mustIcon(icons.AVReplay)
	icStop    = mustIcon(icons.AVStop)
	icCancel  = mustIcon(icons.NavigationClose)

	recordRed = color.NRGBA{R: 0xff, G: 0x3b, B: 0x30, A: 0xff}
	hoverBg   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x18}
	barBg     = color.NRGBA{R: 0x1c, G: 0x1d, B: 0x21, A: 0xff}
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
	paint.FillShape(gtx.Ops, barBg, clip.Rect(full).Op())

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
			l := material.Label(h.th, unit.Sp(14), fmt.Sprintf("Recording in %d…  ·  click to start  ·  Esc cancels", secs))
			l.Color = ui.Text
			l.Alignment = text.Middle
			return l.Layout(gtx)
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

	layout.Inset{Left: unit.Dp(14), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				d := gtx.Dp(12)
				c := recordRed
				if !recording || (gtx.Now.UnixMilli()/500)%2 == 1 {
					c.A = 0x60 // blink while recording, dim otherwise
				}
				paint.FillShape(gtx.Ops, c, clip.Ellipse{Max: image.Pt(d, d)}.Op(gtx.Ops))
				return layout.Dimensions{Size: image.Pt(d, d)}
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(h.th, unit.Sp(15), status)
				l.Color = ui.Text
				l.Font.Weight = 600
				return layout.Inset{Left: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					// The flexed slot is as tall as the bar. W keeps that
					// minimum height, so give the label none: it is then only
					// as tall as its text and W centres it vertically.
					return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						gtx.Constraints.Min.Y = 0
						return l.Layout(gtx)
					})
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return iconButton(gtx, &h.pauseBtn, pauseIcon, ui.Text, enabled)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return iconButton(gtx, &h.restartBtn, icRestart, ui.Text, enabled)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return iconButton(gtx, &h.stopBtn, icStop, recordRed, enabled)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return iconButton(gtx, &h.cancelBtn, icCancel, ui.TextMuted, !finalizing)
			}),
		)
	})
}

func iconButton(gtx layout.Context, btn *widget.Clickable, ic *widget.Icon, fg color.NRGBA, enabled bool) layout.Dimensions {
	size := gtx.Dp(36)
	if !enabled {
		gtx = gtx.Disabled()
		fg.A = 0x50
	}
	gtx.Constraints = layout.Exact(image.Pt(size, size))
	return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if enabled {
			pointer.CursorPointer.Add(gtx.Ops)
			if btn.Hovered() {
				ui.FillRRect(gtx.Ops, image.Rectangle{Max: image.Pt(size, size)}, gtx.Dp(8), hoverBg)
			}
		}
		return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			s := gtx.Dp(22)
			gtx.Constraints = layout.Exact(image.Pt(s, s))
			return ic.Layout(gtx, fg)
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
