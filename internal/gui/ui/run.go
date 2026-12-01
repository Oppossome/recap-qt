// Package ui holds helpers shared by recap-qt's Qt windows (through the miqt
// bindings): the event loop, thread hand-off, window lifecycle, keys,
// monitors, theme, painting, images and layer-shell placement.
package ui

import (
	"log/slog"
	"os"
	"runtime"

	qt "github.com/mappu/miqt/qt6"
	"github.com/mappu/miqt/qt6/mainthread"

	"github.com/Oppossome/recap-qt/internal/appinfo"
)

// Qt must run on the process's main thread. init runs on the main
// goroutine, so locking here keeps that goroutine on the main thread until
// Run starts the event loop.
func init() { runtime.LockOSThread() }

// Run creates the QApplication, executes fn on a new goroutine and runs
// Qt's event loop on the main thread. It never returns: the process exits
// with onDone's exit code once fn finishes.
func Run(fn func() error, onDone func(error) int) {
	newApplication()
	go func() {
		code := onDone(fn())
		os.Exit(code)
	}()
	qt.QApplication_Exec()
}

// newApplication creates the QApplication and applies recap-qt's style.
func newApplication() *qt.QApplication {
	app := qt.NewQApplication(os.Args)
	// Ties windows to the installed desktop file (the Wayland app_id), so
	// the desktop shows the right name and icon.
	qt.QGuiApplication_SetDesktopFileName(appinfo.ID)
	if err := setAppUserModelID(appinfo.ID); err != nil {
		slog.Warn("set AppUserModelID", "err", err)
	}
	// The daemon has no window most of the time; closing the last window
	// must not quit it.
	qt.QGuiApplication_SetQuitOnLastWindowClosed(false)
	installTheme(app)
	return app
}

// Post schedules f on the main thread and returns immediately. Use it from
// Qt callbacks, where Invoke would run f before the callback returns.
func Post(f func()) { mainthread.Start(f) }

// Invoke runs f on the main thread and waits for it to finish. Called on
// the main thread it runs f directly.
func Invoke(f func()) { mainthread.Wait(f) }

// Call runs f on the main thread and returns its result.
func Call[T any](f func() T) T { return mainthread.Wait2(f) }

// Every arranges for f to run on the main thread every interval until it
// returns false or the returned stop function is called. It must be called
// on the main thread. stop may be called from inside f.
func Every(intervalMs uint, f func() bool) (stop func()) {
	timer := qt.NewQTimer()
	stopped := false
	stop = func() {
		if stopped {
			return
		}
		stopped = true
		timer.Stop()
		timer.DeleteLater()
	}
	timer.OnTimeout(func() {
		if stopped {
			return
		}
		if !f() {
			stop()
		}
	})
	timer.Start(int(intervalMs))
	return stop
}
