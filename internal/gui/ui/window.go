package ui

import (
	"context"
	"sync"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// WindowOptions configures NewWindow.
type WindowOptions struct {
	Title string
	// Width and Height are the default size in logical pixels; zero lets
	// GTK size the window from its content.
	Width, Height int
	// MinWidth and MinHeight bound how small the user can resize it.
	MinWidth, MinHeight int
	// Undecorated hides the title bar and borders.
	Undecorated bool
	// Fixed stops the user from resizing the window.
	Fixed bool
}

// Window is a GTK window with a channel that closes when it closes, so a
// goroutine can block until the user closes it.
//
// Closing is tracked through close-request and Close, not GTK's destroy
// signal: gotk4 does not deliver destroy for windows closed with
// gtk_window_close, which left Show functions blocked forever.
type Window struct {
	*gtk.Window
	done     chan struct{}
	doneOnce sync.Once
	onClose  []func()
}

// NewWindow creates a window. It must be called on the main thread.
func NewWindow(o WindowOptions) *Window {
	w := &Window{Window: gtk.NewWindow(), done: make(chan struct{})}
	w.SetTitle(o.Title)
	if o.Width > 0 || o.Height > 0 {
		w.SetDefaultSize(max(o.Width, -1), max(o.Height, -1))
	}
	if o.MinWidth > 0 || o.MinHeight > 0 {
		w.SetSizeRequest(max(o.MinWidth, -1), max(o.MinHeight, -1))
	}
	w.SetDecorated(!o.Undecorated)
	w.SetResizable(!o.Fixed)
	w.AddCSSClass("goshot")
	// The user or the compositor asked to close the window; GTK destroys
	// it after this handler returns false.
	w.ConnectCloseRequest(func() bool {
		w.finish()
		return false
	})
	return w
}

// OnClose runs f on the main thread when the window closes, before it is
// destroyed. Use it to stop timers and release popovers.
func (w *Window) OnClose(f func()) { w.onClose = append(w.onClose, f) }

// Close runs the close handlers, destroys the window and releases Wait.
// It must be called on the main thread.
func (w *Window) Close() {
	w.finish()
	w.Destroy()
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
