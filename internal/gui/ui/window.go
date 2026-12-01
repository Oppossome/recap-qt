package ui

import (
	"context"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"
)

// WindowOptions configures NewWindow.
type WindowOptions struct {
	Title string
	// Width and Height are the initial size in logical pixels; zero lets
	// the layout size the window.
	Width, Height int
	// MinWidth and MinHeight bound how small the user can resize it.
	MinWidth, MinHeight int
	// Undecorated hides the title bar and borders.
	Undecorated bool
	// Fixed stops the user from resizing the window.
	Fixed bool
}

// Window is a top-level Qt widget with a channel that closes when it
// closes, so a goroutine can block until the user closes it. The widget is
// deleted when it closes; nothing may use it after Done is closed.
type Window struct {
	*qt.QWidget
	done     chan struct{}
	doneOnce sync.Once
	closed   bool
	onClose  []func()
}

// NewWindow creates a window. It must be called on the main thread.
func NewWindow(o WindowOptions) *Window {
	w := &Window{QWidget: qt.NewQWidget2(), done: make(chan struct{})}
	w.SetWindowTitle(o.Title)
	w.SetAttribute(qt.WA_DeleteOnClose)
	if o.Undecorated {
		w.SetWindowFlags(w.WindowFlags() | qt.FramelessWindowHint)
	}
	if o.Width > 0 && o.Height > 0 {
		w.Resize(o.Width, o.Height)
	}
	if o.MinWidth > 0 || o.MinHeight > 0 {
		w.SetMinimumSize2(o.MinWidth, o.MinHeight)
	}
	if o.Fixed && o.Width > 0 && o.Height > 0 {
		w.SetFixedSize2(o.Width, o.Height)
	}
	// The user, the compositor or Close asked to close the window; Qt
	// deletes it after this handler returns.
	w.OnCloseEvent(func(super func(*qt.QCloseEvent), ev *qt.QCloseEvent) {
		super(ev)
		w.closed = true
		w.finish()
	})
	return w
}

// OnClose runs f on the main thread when the window closes, before it is
// deleted. Use it to stop timers and release helpers.
func (w *Window) OnClose(f func()) { w.onClose = append(w.onClose, f) }

// Close closes the window, which runs the close handlers, deletes it and
// releases Wait. It must be called on the main thread and is safe to call
// more than once.
func (w *Window) Close() {
	if w.closed {
		return
	}
	w.closed = true
	w.QWidget.Close()
	// Close is ignored for a window that was never shown; finish anyway.
	w.finish()
}

// finish runs the close handlers and closes Done, once.
func (w *Window) finish() {
	w.doneOnce.Do(func() {
		for _, f := range w.onClose {
			f()
		}
		close(w.done)
	})
}

// Every runs f every interval like the package-level Every, and stops it
// when the window closes, so timers never touch a closed window.
func (w *Window) Every(intervalMs uint, f func() bool) (stop func()) {
	stop = Every(intervalMs, f)
	w.OnClose(stop)
	return stop
}

// Post runs f on the main thread like the package-level Post, unless the
// window has closed by then: Qt deletes a closed window's widgets, so f
// would touch freed memory. Use it from goroutines that outlive the window.
func (w *Window) Post(f func()) {
	Post(func() {
		if !w.closed {
			f()
		}
	})
}

// Done is closed once the window has closed.
func (w *Window) Done() <-chan struct{} { return w.done }

// Wait blocks until the window has closed, closing it first if ctx is
// cancelled. It must not be called on the main thread.
func (w *Window) Wait(ctx context.Context) {
	select {
	case <-w.done:
	case <-ctx.Done():
		Post(w.Close)
		<-w.done
	}
}

// cursors holds one QCursor per shape, built on first use.
var cursors = map[qt.CursorShape]*qt.QCursor{}

// SetCursor shows shape over w. It must be called on the main thread.
func SetCursor(w *qt.QWidget, shape qt.CursorShape) {
	c, ok := cursors[shape]
	if !ok {
		c = qt.NewQCursor2(shape)
		cursors[shape] = c
	}
	w.SetCursor(c)
}

// OnShown runs f on the main thread after each time the window is shown,
// once the show event has been handled.
func (w *Window) OnShown(f func()) {
	w.OnShowEvent(func(super func(*qt.QShowEvent), ev *qt.QShowEvent) {
		super(ev)
		Post(f)
	})
}

// HideSettle is how long to wait after hiding recap-qt's windows before
// grabbing the screen, so the compositor has taken them off it.
const HideSettle = 120 * time.Millisecond
