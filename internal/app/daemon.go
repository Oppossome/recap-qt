package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Oppossome/recap-qt/internal/config"
	historyui "github.com/Oppossome/recap-qt/internal/gui/history"
	"github.com/Oppossome/recap-qt/internal/gui/overlay"
	"github.com/Oppossome/recap-qt/internal/gui/quickaccess"
	"github.com/Oppossome/recap-qt/internal/gui/tray"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/history"
	"github.com/Oppossome/recap-qt/internal/ipc"
	"github.com/Oppossome/recap-qt/internal/platform/capture"
	"github.com/Oppossome/recap-qt/internal/platform/hotkey"
	"github.com/Oppossome/recap-qt/internal/platform/notify"
)

// ErrBusy is returned when a capture is requested while one is running.
var ErrBusy = errors.New("a capture is already in progress")

// Daemon is the long-running recap-qt process: it owns the IPC endpoint (and,
// later, the tray icon and hotkeys) and runs one capture at a time.
type Daemon struct {
	ctx     context.Context
	cfgPath string

	mu  sync.Mutex
	cfg config.Config // last successfully loaded config

	busy atomic.Bool

	settingsOpen atomic.Bool

	recMu   sync.Mutex
	recStop chan struct{} // non-nil while recording

	tray *tray.Tray

	// history keeps recent captures; nil when it could not be opened.
	history *history.Store

	hotkeysMu sync.Mutex
	hotkeys   hotkey.Manager
	quit      chan struct{}
	quitOnce  sync.Once
}

// RunDaemon runs the daemon until ctx is cancelled or a quit command
// arrives. It must run inside ui.Run because captures open windows. It
// returns ipc.ErrAlreadyRunning if another daemon is running.
func RunDaemon(ctx context.Context, cfgPath string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		notifyError(ctx, "recap-qt could not start", err)
		return err
	}
	ln, err := ipc.Listen(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d := &Daemon{ctx: ctx, cfgPath: cfgPath, cfg: cfg, quit: make(chan struct{})}
	go cleanDragCache()
	d.history = startHistory(ctx, cfg)

	// The tray starts before IPC so every recording can update it.
	d.tray = tray.Start(tray.Menu{
		CaptureArea:   func() { d.triggerFromTray(ipc.CmdCaptureArea) },
		CaptureScreen: func() { d.triggerFromTray(ipc.CmdCaptureScreen) },
		Record:        d.toggleRecordingFromTray,
		History:       d.ToggleHistory,
		OpenFolder:    d.openSaveFolder,
		Settings:      d.OpenSettings,
		Quit:          d.Quit,
	})
	defer d.tray.Stop()
	d.tray.SetHistoryVisible(d.history != nil && cfg.History.Limit > 0)
	serveErr := make(chan error, 1)
	go func() { serveErr <- ipc.Serve(ctx, ln, d.handle) }()
	d.applyHotkeys(cfg)
	defer d.closeHotkeys()
	slog.Info("recap-qt is running", "config", cfgPath)

	select {
	case <-ctx.Done():
	case <-d.quit:
		slog.Info("quit requested")
	case err := <-serveErr:
		return err
	}
	cancel()
	return <-serveErr
}

// Quit asks the daemon to exit.
func (d *Daemon) Quit() { d.quitOnce.Do(func() { close(d.quit) }) }

// trayMenuCloseDelay is how long a capture started from the tray menu
// waits, so the menu has closed before the screen is frozen.
const trayMenuCloseDelay = 400 * time.Millisecond

// Trigger runs a command from a hotkey or tray click: History toggles its
// overlay, everything else starts a capture. Errors are shown as
// notifications since there is no terminal to report to.
func (d *Daemon) Trigger(cmd ipc.Command) {
	if cmd == ipc.CmdHistory {
		d.ToggleHistory()
		return
	}
	d.triggerAfter(cmd, 0)
}

// triggerFromTray starts a capture once the tray menu has closed.
func (d *Daemon) triggerFromTray(cmd ipc.Command) { d.triggerAfter(cmd, trayMenuCloseDelay) }

// triggerAfter starts a capture after delay, unless the daemon stops first.
func (d *Daemon) triggerAfter(cmd ipc.Command, delay time.Duration) {
	go func() {
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-d.ctx.Done():
				return
			}
		}
		_, err := d.capture(ipc.Request{Command: cmd})
		switch {
		case err == nil, errors.Is(err, ErrCancelled), errors.Is(err, ErrNoText):
		case errors.Is(err, ErrBusy):
			slog.Info("ignoring capture request: capture already in progress")
		default:
			slog.Error("capture failed", "err", err)
			notifyError(d.ctx, "Capture failed", err)
		}
	}()
}

// handle serves an IPC request.
func (d *Daemon) handle(_ context.Context, req ipc.Request) ipc.Response {
	switch req.Command {
	case ipc.CmdPing:
		return ipc.Response{}
	case ipc.CmdSettings:
		d.OpenSettings()
		return ipc.Response{}
	case ipc.CmdHistory:
		d.ToggleHistory()
		return ipc.Response{}
	case ipc.CmdQuit:
		d.Quit()
		return ipc.Response{}
	case ipc.CmdCaptureArea, ipc.CmdCaptureScreen, ipc.CmdRecordArea, ipc.CmdRecordScreen, ipc.CmdRecordStop, ipc.CmdOCR:
		res, err := d.capture(req)
		switch {
		case errors.Is(err, ErrCancelled):
			return ipc.Response{Cancelled: true}
		case err != nil:
			return ipc.Response{Error: err.Error()}
		}
		return ipc.Response{Path: res.Path, Text: res.Text}
	default:
		return ipc.Response{Error: fmt.Sprintf("command %q is not supported yet", req.Command)}
	}
}

// capture runs one capture with the current config and the request's
// overrides. Capture area, record area and OCR open the capture screen in
// the matching mode. It returns the saved path and, for text, the text.
func (d *Daemon) capture(req ipc.Request) (InteractiveResult, error) {
	recordCmd := req.Command == ipc.CmdRecordArea || req.Command == ipc.CmdRecordScreen
	// A record command during a recording stops it (hotkey toggle).
	if req.Command == ipc.CmdRecordStop || (recordCmd && d.recording()) {
		if !d.stopRecording() {
			return InteractiveResult{}, errors.New("nothing is being recorded")
		}
		return InteractiveResult{}, nil
	}
	if !d.busy.CompareAndSwap(false, true) {
		return InteractiveResult{}, ErrBusy
	}
	// History and the popups from earlier captures stay out of this one.
	// Once this capture's own popup shows, the popups come back and the
	// next capture may start while they stay up.
	hidHistory := historyui.Hide()
	restorePopups, hidPopups := quickaccess.HideAll()
	if hidHistory || hidPopups {
		time.Sleep(ui.HideSettle)
	}
	detach := sync.OnceFunc(func() {
		restorePopups()
		d.busy.Store(false)
	})
	defer detach()

	cfg := d.reloadConfig()
	if req.Backend != "" {
		b, err := capture.ParseBackend(req.Backend)
		if err != nil {
			return InteractiveResult{}, err
		}
		cfg.Backend = b
	}
	switch req.Command {
	case ipc.CmdRecordScreen:
		stop := d.beginRecording()
		defer d.endRecording()
		path, err := Record(d.ctx, RecordOptions{Config: cfg, FullScreen: true, NoSave: req.NoSave, Stop: stop, OnPopup: detach, History: d.history})
		return InteractiveResult{Path: path}, err
	case ipc.CmdCaptureScreen:
		res, err := CaptureFullScreen(d.ctx, d.captureOptions(cfg, req, detach))
		return InteractiveResult{Path: res.Path, Rect: res.Rect}, err
	case ipc.CmdOCR:
		// Fail before the capture screen, not after the user selected.
		if _, err := ocrLanguages(d.ctx, cfg); err != nil {
			return InteractiveResult{}, err
		}
		return d.interactive(cfg, req, overlay.ModeText, detach)
	case ipc.CmdRecordArea:
		return d.interactive(cfg, req, overlay.ModeRecord, detach)
	default:
		return d.interactive(cfg, req, overlay.ModeScreenshot, detach)
	}
}

// interactive opens the capture screen in mode. A recording started from
// it is marked as running, so the record hotkey and tray item stop it.
func (d *Daemon) interactive(cfg config.Config, req ipc.Request, mode overlay.Mode, onPopup func()) (InteractiveResult, error) {
	return Interactive(d.ctx, InteractiveOptions{
		CaptureAreaOptions: d.captureOptions(cfg, req, onPopup),
		Mode:               mode,
		BeginRecording: func() (<-chan struct{}, func()) {
			return d.beginRecording(), d.endRecording
		},
	})
}

// toggleRecordingFromTray stops the running recording, or else opens the
// capture screen to record an area.
func (d *Daemon) toggleRecordingFromTray() {
	if !d.stopRecording() {
		d.triggerFromTray(ipc.CmdRecordArea)
	}
}

// beginRecording marks a recording as running and returns the channel
// that stopRecording closes.
func (d *Daemon) beginRecording() <-chan struct{} {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	d.recStop = make(chan struct{})
	d.tray.SetRecording(true)
	return d.recStop
}

func (d *Daemon) endRecording() {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	d.recStop = nil
	d.tray.SetRecording(false)
}

func (d *Daemon) recording() bool {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	return d.recStop != nil
}

// stopRecording asks the running recording to stop and save. It reports
// whether a recording was running.
func (d *Daemon) stopRecording() bool {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	if d.recStop == nil {
		return false
	}
	select {
	case <-d.recStop: // already requested
	default:
		close(d.recStop)
	}
	return true
}

// reloadConfig re-reads the config so edits apply without a restart. An
// invalid file keeps the last good config and tells the user.
func (d *Daemon) reloadConfig() config.Config {
	d.mu.Lock()
	defer d.mu.Unlock()
	cfg, err := config.Load(d.cfgPath)
	if err != nil {
		slog.Error("config reload failed; using the previous settings", "err", err)
		notifyError(d.ctx, "recap-qt settings are invalid", fmt.Errorf("%w (using the previous settings)", err))
		return d.cfg
	}
	d.cfg = cfg
	d.applyHistoryLimit(cfg)
	return cfg
}

func notifyError(ctx context.Context, summary string, err error) {
	nerr := notify.Send(ctx, notify.Notification{Summary: summary, Body: err.Error(), Urgency: notify.Critical})
	if nerr != nil && !errors.Is(nerr, notify.ErrUnsupported) {
		slog.Warn("could not show notification", "err", nerr)
	}
}

// openSaveFolder opens the configured screenshot folder.
func (d *Daemon) openSaveFolder() {
	dir, err := d.reloadConfig().ResolvedSaveDir()
	if err == nil {
		err = openFolder(dir)
	}
	if err != nil {
		slog.Error("open screenshot folder", "err", err)
		notifyError(d.ctx, "Could not open the screenshot folder", err)
	}
}

// hotkeyBindings returns the global shortcuts configured in cfg. Hotkey
// strings are validated when the config is loaded.
func hotkeyBindings(cfg config.Config) []hotkey.Binding {
	parse := func(s string) hotkey.Hotkey {
		h, _ := hotkey.Parse(s) //nolint:errcheck // validated by config.Load
		return h
	}
	return []hotkey.Binding{
		{ID: string(ipc.CmdCaptureArea), Description: "Capture an area or window", Key: parse(cfg.Hotkeys.CaptureArea)},
		{ID: string(ipc.CmdCaptureScreen), Description: "Capture all screens", Key: parse(cfg.Hotkeys.CaptureScreen)},
		{ID: string(ipc.CmdRecordArea), Description: "Record an area (press again to stop)", Key: parse(cfg.Hotkeys.RecordArea)},
		{ID: string(ipc.CmdRecordScreen), Description: "Record all screens (press again to stop)", Key: parse(cfg.Hotkeys.RecordScreen)},
		{ID: string(ipc.CmdOCR), Description: "Select an area and copy its text", Key: parse(cfg.Hotkeys.OCR)},
		{ID: string(ipc.CmdHistory), Description: "Show recent captures (press again to close)", Key: parse(cfg.Hotkeys.History)},
	}
}

// applyHotkeys (re)registers the global shortcuts from cfg. Problems are
// reported as a notification; captures stay available from the tray and
// the CLI.
func (d *Daemon) applyHotkeys(cfg config.Config) {
	d.hotkeysMu.Lock()
	defer d.hotkeysMu.Unlock()
	d.closeHotkeysLocked()
	mgr, err := hotkey.Register(d.ctx, hotkeyBindings(cfg), func(id string) { d.Trigger(ipc.Command(id)) })
	d.hotkeys = mgr
	switch {
	case err == nil:
		slog.Info("global hotkeys registered", "capture_area", cfg.Hotkeys.CaptureArea, "capture_screen", cfg.Hotkeys.CaptureScreen)
	case errors.Is(err, hotkey.ErrUnsupported):
		slog.Warn("global hotkeys unavailable", "err", err)
		notifyError(d.ctx, "recap-qt hotkeys are unavailable", err)
	default:
		slog.Warn("some global hotkeys could not be registered", "err", err)
		notifyError(d.ctx, "Some recap-qt hotkeys could not be registered", err)
	}
}

func (d *Daemon) closeHotkeys() {
	d.hotkeysMu.Lock()
	defer d.hotkeysMu.Unlock()
	d.closeHotkeysLocked()
}

// closeHotkeysLocked unregisters the current hotkeys. d.hotkeysMu must be held.
func (d *Daemon) closeHotkeysLocked() {
	if d.hotkeys != nil {
		if err := d.hotkeys.Close(); err != nil {
			slog.Warn("unregister hotkeys", "err", err)
		}
		d.hotkeys = nil
	}
}

// OpenSettings shows the settings window (one at a time). Saving applies
// the new hotkeys immediately; other settings apply to the next capture.
func (d *Daemon) OpenSettings() {
	if !d.settingsOpen.CompareAndSwap(false, true) {
		slog.Info("settings window is already open")
		return
	}
	go func() {
		defer d.settingsOpen.Store(false)
		err := ShowSettings(d.ctx, d.cfgPath, d.reloadConfig(), d.history, func(cfg config.Config) {
			d.mu.Lock()
			d.cfg = cfg
			d.mu.Unlock()
			d.applyHotkeys(cfg)
			d.applyHistoryLimit(cfg)
		})
		if err != nil {
			slog.Error("settings window", "err", err)
			notifyError(d.ctx, "Could not open recap-qt settings", err)
		}
	}()
}

// captureOptions are the area-capture options for a request.
func (d *Daemon) captureOptions(cfg config.Config, req ipc.Request, onPopup func()) CaptureAreaOptions {
	return CaptureAreaOptions{Config: cfg, ConfigPath: d.cfgPath, NoSave: req.NoSave, OnPopup: onPopup, History: d.history}
}
