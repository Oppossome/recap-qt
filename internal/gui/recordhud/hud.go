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
	"math"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/kit"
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
	// when known (record.PixelsPerUnit). The scale of the monitor under
	// Area is used otherwise.
	PixelsPerUnit float64
}

// The bar is a single tool-pill row: one 32px button plus padding tall.
const (
	barWidthDp  = 320
	barHeightDp = 32 + 2*kit.S1
	tickMs      = 100 // countdown, timer and blinking dot
	barMarginDp = 12  // gap above the bar at the top centre
)

var (
	recordRed = color.NRGBA{R: 0xff, G: 0x3b, B: 0x30, A: 0xff}

	framePaused = color.NRGBA{R: 0xff, G: 0xb3, B: 0x00, A: 0xff}
	frameIdle   = color.NRGBA{R: 0xd0, G: 0xd0, B: 0xd0, A: 0xff} // countdown, saving
)

// Run shows the bar, drives ctrl through the recording and blocks until it
// finishes. It returns the recorded file, or ErrCancelled.
func Run(ctx context.Context, ctrl *record.Controller, opts Options) (string, error) {
	h := &hud{
		ctx: ctx, ctrl: ctrl, frame: new(frame),
		countdownEnd: time.Now().Add(opts.Countdown), counting: opts.Countdown > 0,
	}
	ui.Invoke(func() { h.build(opts) })

	if opts.Stop != nil {
		go func() {
			select {
			case <-opts.Stop:
				ui.Post(h.requestStop)
			case <-h.win.Done():
			}
		}()
	}
	go func() { // refresh on recorder state changes
		for {
			select {
			case <-ctrl.Changes():
				ui.Post(h.refresh)
			case <-h.win.Done():
				return
			}
		}
	}()

	h.win.Wait(ctx)
	if ctx.Err() != nil {
		h.cancel()
	}
	h.wg.Wait()
	return h.outcome()
}

// hud is built and updated on the main thread. Recorder operations run in
// goroutines; the fields they write are guarded by mu.
type hud struct {
	ctx   context.Context
	ctrl  *record.Controller
	frame *frame

	countdownEnd time.Time
	counting     bool

	win        *ui.Window
	stack      *qt.QStackedWidget
	countLabel *qt.QLabel
	controls   *qt.QWidget
	dot        *qt.QWidget
	status     *qt.QLabel
	pauseBtn   *qt.QToolButton
	restartBtn *qt.QToolButton
	cancelBtn  *qt.QToolButton
	stopBtn    *qt.QToolButton
	// shownPaused and shownLit are what the pause button and the dot show.
	shownPaused bool
	shownLit    bool

	wg   sync.WaitGroup
	mu   sync.Mutex
	busy bool
	path string
	err  error
	done bool
}

func (h *hud) build(opts Options) {
	h.win = ui.NewWindow(ui.WindowOptions{
		Title:       placement.RecordingTitle,
		Width:       barWidthDp,
		Height:      barHeightDp,
		Undecorated: true,
		Fixed:       true,
	})
	h.win.SetWindowFlags(h.win.WindowFlags() | overlayFlags)

	panel := qt.NewQFrame2()
	kit.Name(panel.QObject, "kitToolPill")
	pl := qt.NewQVBoxLayout(panel.QWidget)
	pl.SetContentsMargins(0, 0, 0, 0)
	h.stack = qt.NewQStackedWidget2()
	h.stack.AddWidget(h.countdownView())
	h.stack.AddWidget(h.controlsView())
	if !h.counting {
		h.stack.SetCurrentWidget(h.controls)
	}
	pl.AddWidget(h.stack.QWidget)
	root := qt.NewQVBoxLayout(h.win.QWidget)
	root.SetContentsMargins(0, 0, 0, 0)
	root.AddWidget(panel.QWidget)
	h.win.OnClose(ui.OnKeyCapture(h.win.QWidget, func(k ui.Key) bool {
		if h.counting && k.Code == qt.Key_Escape {
			h.cancel()
			h.win.Close()
			return true
		}
		return false
	}))

	h.placeWindows(opts)
	h.win.Every(tickMs, func() bool { h.refresh(); return true })
	// The frame shares the bar's lifetime.
	h.win.OnClose(h.frame.close)
	if !h.counting {
		h.start()
	}
	h.refresh()
	h.win.Show()
}

// placeWindows puts the bar beside the recorded area and opens the frame
// around it, or puts the bar at the top centre when there is no area, no
// room outside it, or no way to position windows exactly.
func (h *hud) placeWindows(opts Options) {
	layer := ui.LayerShellSupported()
	if !opts.Area.Empty() && (layer || placement.CanPlaceAt()) {
		// Layout is in compositor units: logical pixels on Wayland, and
		// on X11 and Windows pixels divided by the display scale.
		unit := float32(opts.PixelsPerUnit)
		if unit <= 0 {
			unit = 1
			if m, ok := ui.MonitorAt(opts.Area.Min); ok && m.Scale > 0 {
				unit = float32(m.Scale)
			}
		}
		a := arrange(toDp(opts.Area, unit), toDp(opts.Screen, unit), image.Pt(barWidthDp, barHeightDp))
		h.frame.setColour(h.frameColour(h.ctrl.State()))
		h.frame.open(a.frame, unit)
		if a.barBeside {
			h.win.SetWindowTitle(placement.RecordingPartTitle(placement.RecordingBar, a.bar))
			placeWindow(h.win, a.bar, toPx(a.bar, unit), "recording bar")
			h.setKeyboard()
			return
		}
	}
	if layer {
		ui.MakeLayer(h.win.QWidget, ui.LayerOptions{
			Namespace: "goshot-recording",
			Anchor:    ui.Edges{Top: true},
			Margins:   ui.Margins{Top: barMarginDp},
		})
		h.setKeyboard()
		return
	}
	h.win.OnShown(func() {
		scale := h.win.DevicePixelRatioF()
		err := placement.Place(ui.NativeHandle(h.win.QWidget), placement.TopCenter(int(math.Round(barMarginDp*scale))))
		if err != nil && !errors.Is(err, placement.ErrCompositorPlaced) {
			slog.Warn("could not position the recording bar", "err", err)
		}
	})
}

// setKeyboard gives a layer-shell bar the keyboard during the countdown, so
// Esc cancels, and releases it afterwards.
func (h *hud) setKeyboard() {
	if !ui.LayerShellSupported() {
		return
	}
	if h.counting {
		ui.SetLayerKeyboard(h.win.QWidget, ui.KeyboardExclusive)
	} else {
		ui.SetLayerKeyboard(h.win.QWidget, ui.KeyboardNone)
	}
}

// countdownView is the whole bar as one button: clicking skips the
// countdown.
func (h *hud) countdownView() *qt.QWidget {
	btn := qt.NewQPushButton2()
	kit.Name(btn.QObject, "kitCountdown")
	ui.SetCursor(btn.QWidget, qt.PointingHandCursor)
	l := qt.NewQHBoxLayout(btn.QWidget)
	l.SetContentsMargins(kit.S3, 0, kit.S3, 0)
	l.AddStretch()
	h.countLabel = qt.NewQLabel2()
	h.countLabel.SetAttribute(qt.WA_TransparentForMouseEvents)
	l.AddWidget(h.countLabel.QWidget)
	l.AddSpacing(kit.S3)
	hint := kit.Hint("cancels", "Esc")
	hint.SetAttribute(qt.WA_TransparentForMouseEvents)
	l.AddWidget(hint)
	l.AddStretch()
	btn.OnClicked(h.endCountdown)
	return btn.QWidget
}

// controlsView is the tool-pill row: status, then button groups split by
// separators, with the primary action (Stop) filled and last.
func (h *hud) controlsView() *qt.QWidget {
	h.dot = qt.NewQWidget2()
	h.dot.SetFixedSize2(10, 10)
	h.dot.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p := ui.NewPainter(h.dot)
		defer p.End()
		c := recordRed
		if !h.dotLit() {
			c.A = 0x60
		}
		ui.FillCircle(p, 5, 5, 5, c)
	})
	h.status = qt.NewQLabel2()
	kit.Name(h.status.QObject, "kitMono")

	pill := kit.NewToolPill()
	kit.Name(pill.QObject, "kitFlatPill")
	h.pauseBtn = pill.AddTool(icons.AVPause, "Pause", false)
	h.pauseBtn.OnClicked(h.togglePause)
	h.restartBtn = pill.AddTool(icons.AVReplay, "Restart", false)
	h.restartBtn.OnClicked(h.restart)
	pill.AddSeparator()
	h.cancelBtn = pill.AddTool(icons.NavigationClose, "Cancel", false)
	h.cancelBtn.OnClicked(func() {
		h.cancel()
		h.win.Close()
	})
	h.stopBtn = pill.AddTool(icons.AVStop, "Stop and save", false)
	kit.Name(h.stopBtn.QObject, "kitRecordStop")
	h.stopBtn.OnClicked(h.stop)

	h.controls = qt.NewQWidget2()
	l := qt.NewQHBoxLayout(h.controls)
	l.SetContentsMargins(kit.S3, 0, 0, 0)
	l.SetSpacing(kit.S2)
	l.AddWidget(h.dot)
	l.AddWidget2(h.status.QWidget, 1)
	l.AddWidget(pill.QWidget)
	return h.controls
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

// refresh updates the bar from the countdown and the recorder, and closes
// it once the recording has finished.
func (h *hud) refresh() {
	h.mu.Lock()
	busy, done := h.busy, h.done
	h.mu.Unlock()
	if done && !busy {
		h.win.Close()
		return
	}
	state := h.ctrl.State()
	h.frame.setColour(h.frameColour(state))

	if h.counting {
		left := time.Until(h.countdownEnd)
		if left <= 0 {
			h.endCountdown()
			return
		}
		h.countLabel.SetText(fmt.Sprintf("Recording in %d…  Click to start", int(left.Seconds())+1))
		return
	}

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
	h.status.SetText(status)

	if paused != h.shownPaused {
		h.shownPaused = paused
		icon, tip := icons.AVPause, "Pause"
		if paused {
			icon, tip = icons.AVPlayArrow, "Resume"
		}
		h.pauseBtn.SetIcon(ui.Icon(icon, 16, ui.Colors().Fg))
		h.pauseBtn.SetToolTip(tip)
	}
	enabled := (recording || paused) && !busy
	h.pauseBtn.SetEnabled(enabled)
	h.restartBtn.SetEnabled(enabled)
	h.stopBtn.SetEnabled(enabled)
	h.cancelBtn.SetEnabled(!finalizing)
	if lit := h.dotLit(); lit != h.shownLit {
		h.shownLit = lit
		h.dot.Update()
	}
}

// endCountdown starts recording, early when the user clicks the bar.
func (h *hud) endCountdown() {
	if !h.counting {
		return
	}
	h.counting = false
	h.setKeyboard()
	h.stack.SetCurrentWidget(h.controls)
	h.start()
	h.refresh()
}

// do runs a recorder operation off the main thread.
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
		ui.Post(h.refresh)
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
	if h.counting {
		h.cancel()
		h.win.Close()
		return
	}
	if s := h.ctrl.State(); s == record.StateRecording || s == record.StatePaused {
		h.stop()
	}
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

// formatElapsed renders d as M:SS (or H:MM:SS).
func formatElapsed(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// dotLit reports whether the recording dot is bright: it blinks every half
// second while recording and stays dim otherwise.
func (h *hud) dotLit() bool {
	return h.ctrl.State() == record.StateRecording && (time.Now().UnixMilli()/500)%2 == 0
}
