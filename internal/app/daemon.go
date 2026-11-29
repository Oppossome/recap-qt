package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/ipc"
	"github.com/Oppossome/goshot/internal/platform/capture"
	"github.com/Oppossome/goshot/internal/platform/hotkey"
	"github.com/Oppossome/goshot/internal/platform/notify"
	"github.com/Oppossome/goshot/internal/platform/tray"
)

// ErrBusy is returned when a capture is requested while one is running.
var ErrBusy = errors.New("a capture is already in progress")

// Daemon is the long-running goshot process: it owns the IPC endpoint (and,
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
		notifyError(ctx, "goshot could not start", err)
		return err
	}
	ln, err := ipc.Listen(ctx)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	d := &Daemon{ctx: ctx, cfgPath: cfgPath, cfg: cfg, quit: make(chan struct{})}

	serveErr := make(chan error, 1)
	go func() { serveErr <- ipc.Serve(ctx, ln, d.handle) }()
	stopTray := tray.Start(tray.Menu{
		CaptureArea:   func() { d.Trigger(ipc.CmdCaptureArea) },
		CaptureScreen: func() { d.Trigger(ipc.CmdCaptureScreen) },
		RecordArea:    func() { d.Trigger(ipc.CmdRecordArea) },
		RecordScreen:  func() { d.Trigger(ipc.CmdRecordScreen) },
		StopRecording: func() { d.stopRecording() },
		OpenFolder:    d.openSaveFolder,
		Settings:      d.OpenSettings,
		Quit:          d.Quit,
	})
	defer stopTray()
	d.applyHotkeys(cfg)
	defer d.closeHotkeys()
	slog.Info("goshot is running", "config", cfgPath)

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

// Trigger starts a capture from a hotkey or tray click. Errors are shown as
// notifications since there is no terminal to report to.
func (d *Daemon) Trigger(cmd ipc.Command) {
	go func() {
		_, err := d.capture(ipc.Request{Command: cmd})
		switch {
		case err == nil, errors.Is(err, ErrCancelled):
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
	case ipc.CmdQuit:
		d.Quit()
		return ipc.Response{}
	case ipc.CmdCaptureArea, ipc.CmdCaptureScreen, ipc.CmdRecordArea, ipc.CmdRecordScreen, ipc.CmdRecordStop:
		path, err := d.capture(req)
		switch {
		case errors.Is(err, ErrCancelled):
			return ipc.Response{Cancelled: true}
		case err != nil:
			return ipc.Response{Error: err.Error()}
		}
		return ipc.Response{Path: path}
	default:
		return ipc.Response{Error: fmt.Sprintf("command %q is not supported yet", req.Command)}
	}
}

// capture runs one capture with the current config and the request's
// overrides.
func (d *Daemon) capture(req ipc.Request) (string, error) {
	recordCmd := req.Command == ipc.CmdRecordArea || req.Command == ipc.CmdRecordScreen
	// A record command during a recording stops it (hotkey toggle).
	if req.Command == ipc.CmdRecordStop || (recordCmd && d.recording()) {
		if !d.stopRecording() {
			return "", errors.New("nothing is being recorded")
		}
		return "", nil
	}
	if !d.busy.CompareAndSwap(false, true) {
		return "", ErrBusy
	}
	defer d.busy.Store(false)

	cfg := d.reloadConfig()
	if req.Backend != "" {
		b, err := capture.ParseBackend(req.Backend)
		if err != nil {
			return "", err
		}
		cfg.Backend = b
	}
	switch req.Command {
	case ipc.CmdRecordArea, ipc.CmdRecordScreen:
		stop := d.beginRecording()
		defer d.endRecording()
		return Record(d.ctx, RecordOptions{Config: cfg, FullScreen: req.Command == ipc.CmdRecordScreen, NoSave: req.NoSave, Stop: stop})
	case ipc.CmdCaptureScreen:
		res, err := CaptureFullScreen(d.ctx, CaptureAreaOptions{Config: cfg, NoSave: req.NoSave})
		return res.Path, err
	default:
		res, err := CaptureArea(d.ctx, CaptureAreaOptions{Config: cfg, NoSave: req.NoSave})
		return res.Path, err
	}
}

// beginRecording marks a recording as running and returns the channel
// that stopRecording closes.
func (d *Daemon) beginRecording() <-chan struct{} {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	d.recStop = make(chan struct{})
	return d.recStop
}

func (d *Daemon) endRecording() {
	d.recMu.Lock()
	defer d.recMu.Unlock()
	d.recStop = nil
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
		notifyError(d.ctx, "goshot settings are invalid", fmt.Errorf("%w (using the previous settings)", err))
		return d.cfg
	}
	d.cfg = cfg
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
		notifyError(d.ctx, "goshot hotkeys are unavailable", err)
	default:
		slog.Warn("some global hotkeys could not be registered", "err", err)
		notifyError(d.ctx, "Some goshot hotkeys could not be registered", err)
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
		err := ShowSettings(d.ctx, d.cfgPath, d.reloadConfig(), func(cfg config.Config) {
			d.mu.Lock()
			d.cfg = cfg
			d.mu.Unlock()
			d.applyHotkeys(cfg)
		})
		if err != nil {
			slog.Error("settings window", "err", err)
			notifyError(d.ctx, "Could not open goshot settings", err)
		}
	}()
}
