// Package ui holds helpers shared by goshot's GTK windows: the main loop,
// thread hand-off, window lifecycle, theme, cairo drawing and images.
package ui

import (
	"image"
	"image/color"
	"math"
	"os"
	"runtime"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// GTK must run on the process's main thread. init runs on the main
// goroutine, so locking here keeps that goroutine on the main thread until
// Run starts the GTK main loop.
func init() { runtime.LockOSThread() }

// Run initialises GTK, executes fn on a new goroutine and runs the GTK main
// loop on the main thread. It never returns: the process exits with onDone's
// exit code once fn finishes.
func Run(fn func() error, onDone func(error) int) {
	gtk.Init()
	installTheme()
	go func() {
		code := onDone(fn())
		os.Exit(code)
	}()
	glib.NewMainLoop(nil, false).Run()
}

// Post schedules f on the GTK main thread and returns immediately. Use it
// from GTK callbacks, where Invoke would deadlock.
func Post(f func()) {
	glib.IdleAdd(f)
}

// Invoke runs f on the GTK main thread and waits for it to finish. It must
// not be called from the main thread itself (for example inside a GTK signal
// handler); use Post there.
func Invoke(f func()) {
	done := make(chan struct{})
	glib.IdleAdd(func() {
		defer close(done)
		f()
	})
	<-done
}

// Call runs f on the GTK main thread and returns its result. The same
// restrictions as Invoke apply.
func Call[T any](f func() T) T {
	var v T
	Invoke(func() { v = f() })
	return v
}

// Every arranges for f to run on the main thread every interval until it
// returns false or the returned stop function is called.
//
// stop may be called from inside f (for example when f closes the window
// that owns the timer); the source is then removed by f's return instead
// of a second, invalid removal.
func Every(intervalMs uint, f func() bool) (stop func()) {
	stopped, running := false, false
	handle := glib.TimeoutAdd(intervalMs, func() bool {
		if stopped {
			return false
		}
		running = true
		keep := f()
		running = false
		if stopped || !keep {
			stopped = true
			return false
		}
		return true
	})
	return func() {
		if stopped {
			return
		}
		stopped = true
		if !running {
			glib.SourceRemove(handle)
		}
	}
}

// Colours shared by goshot windows.
var (
	Accent     = color.NRGBA{R: 0x3d, G: 0x8b, B: 0xff, A: 0xff}
	Panel      = color.NRGBA{R: 0x1f, G: 0x21, B: 0x26, A: 0xf2}
	PanelLight = color.NRGBA{R: 0x33, G: 0x36, B: 0x3d, A: 0xff}
	Text       = color.NRGBA{R: 0xf2, G: 0xf3, B: 0xf5, A: 0xff}
	TextMuted  = color.NRGBA{R: 0xa8, G: 0xad, B: 0xb8, A: 0xff}
	Dim        = color.NRGBA{A: 0x78}
)

// SetColor makes c the cairo source colour.
func SetColor(cr *cairo.Context, c color.NRGBA) {
	cr.SetSourceRGBA(float64(c.R)/255, float64(c.G)/255, float64(c.B)/255, float64(c.A)/255)
}

// FillRect paints r with c.
func FillRect(cr *cairo.Context, r image.Rectangle, c color.NRGBA) {
	if r.Empty() {
		return
	}
	SetColor(cr, c)
	cr.Rectangle(float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()))
	cr.Fill()
}

// RRectPath adds a rounded rectangle path for r to cr. radius is clamped
// to half the shorter side.
func RRectPath(cr *cairo.Context, x, y, w, h, radius float64) {
	radius = math.Max(0, math.Min(radius, math.Min(w, h)/2))
	cr.NewSubPath()
	cr.Arc(x+w-radius, y+radius, radius, -math.Pi/2, 0)
	cr.Arc(x+w-radius, y+h-radius, radius, 0, math.Pi/2)
	cr.Arc(x+radius, y+h-radius, radius, math.Pi/2, math.Pi)
	cr.Arc(x+radius, y+radius, radius, math.Pi, 3*math.Pi/2)
	cr.ClosePath()
}

// FillRRect paints a rounded rectangle.
func FillRRect(cr *cairo.Context, r image.Rectangle, radius int, c color.NRGBA) {
	if r.Empty() {
		return
	}
	SetColor(cr, c)
	RRectPath(cr, float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()), float64(radius))
	cr.Fill()
}

// StrokeRRect draws a 1px outline along the inside of the rounded
// rectangle r.
func StrokeRRect(cr *cairo.Context, r image.Rectangle, radius int, c color.NRGBA) {
	if r.Empty() {
		return
	}
	SetColor(cr, c)
	cr.SetLineWidth(1)
	RRectPath(cr, float64(r.Min.X)+0.5, float64(r.Min.Y)+0.5, float64(r.Dx())-1, float64(r.Dy())-1, float64(radius))
	cr.Stroke()
}

// StrokeRect draws a border of the given width inside r.
func StrokeRect(cr *cairo.Context, r image.Rectangle, width int, c color.NRGBA) {
	FillRect(cr, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+width), c)
	FillRect(cr, image.Rect(r.Min.X, r.Max.Y-width, r.Max.X, r.Max.Y), c)
	FillRect(cr, image.Rect(r.Min.X, r.Min.Y, r.Min.X+width, r.Max.Y), c)
	FillRect(cr, image.Rect(r.Max.X-width, r.Min.Y, r.Max.X, r.Max.Y), c)
}

// DimOutside darkens everything in area except hole.
func DimOutside(cr *cairo.Context, area, hole image.Rectangle, c color.NRGBA) {
	hole = hole.Intersect(area)
	if hole.Empty() {
		FillRect(cr, area, c)
		return
	}
	FillRect(cr, image.Rect(area.Min.X, area.Min.Y, area.Max.X, hole.Min.Y), c)
	FillRect(cr, image.Rect(area.Min.X, hole.Max.Y, area.Max.X, area.Max.Y), c)
	FillRect(cr, image.Rect(area.Min.X, hole.Min.Y, hole.Min.X, hole.Max.Y), c)
	FillRect(cr, image.Rect(hole.Max.X, hole.Min.Y, area.Max.X, hole.Max.Y), c)
}

// ClipRRect saves cr's state and clips to the rounded rectangle r; pair it
// with cr.Restore().
func ClipRRect(cr *cairo.Context, r image.Rectangle, radius float64) {
	cr.Save()
	RRectPath(cr, float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()), radius)
	cr.Clip()
}

// FillCircle paints a disc of radius r centred on (x, y).
func FillCircle(cr *cairo.Context, x, y, r float64, c color.NRGBA) {
	SetColor(cr, c)
	cr.NewPath()
	cr.Arc(x, y, r, 0, 2*math.Pi)
	cr.Fill()
}
