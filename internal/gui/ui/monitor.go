package ui

import (
	"image"

	qt "github.com/mappu/miqt/qt6"
)

// Monitor is a display output in global logical coordinates.
type Monitor struct {
	Screen *qt.QScreen
	// Bounds is the output's area in logical (compositor) pixels.
	Bounds image.Rectangle
	// Scale is how many device pixels make one logical pixel.
	Scale float64
}

// Monitors lists the outputs. It must be called on the main thread.
func Monitors() []Monitor {
	screens := qt.QGuiApplication_Screens()
	out := make([]Monitor, 0, len(screens))
	for _, s := range screens {
		out = append(out, Monitor{Screen: s, Bounds: rectOf(s.Geometry()), Scale: s.DevicePixelRatio()})
	}
	return out
}

// MonitorAt returns the output containing p (logical pixels), or the first
// output when none does. ok is false when there are no outputs.
func MonitorAt(p image.Point) (Monitor, bool) {
	return monitorAt(Monitors(), p)
}

func monitorAt(monitors []Monitor, p image.Point) (Monitor, bool) {
	if len(monitors) == 0 {
		return Monitor{}, false
	}
	for _, m := range monitors {
		if p.In(m.Bounds) {
			return m, true
		}
	}
	return monitors[0], true
}

// rectOf converts a QRect to an image.Rectangle.
func rectOf(r *qt.QRect) image.Rectangle {
	return image.Rect(r.X(), r.Y(), r.X()+r.Width(), r.Y()+r.Height())
}

// QRect converts an image.Rectangle to a QRect. Go's garbage collector
// frees it.
func QRect(r image.Rectangle) *qt.QRect {
	q := qt.NewQRect4(r.Min.X, r.Min.Y, r.Dx(), r.Dy())
	q.GoGC()
	return q
}

// QRectF converts an image.Rectangle to a QRectF. Go's garbage
// collector frees it.
func QRectF(r image.Rectangle) *qt.QRectF {
	q := qt.NewQRectF4(float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()))
	q.GoGC()
	return q
}
