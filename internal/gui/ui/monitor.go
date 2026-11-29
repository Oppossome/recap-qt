package ui

import (
	"image"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
)

// Monitor is a display output in global logical coordinates.
type Monitor struct {
	*gdk.Monitor
	// Bounds is the output's area in logical (compositor) pixels.
	Bounds image.Rectangle
	// Scale is how many device pixels make one logical pixel.
	Scale float64
}

// Monitors lists the outputs of the default display. It must be called on
// the main thread.
func Monitors() []Monitor {
	display := gdk.DisplayGetDefault()
	if display == nil {
		return nil
	}
	list := display.Monitors()
	out := make([]Monitor, 0, list.NItems())
	for i := range list.NItems() {
		m, ok := list.Item(i).Cast().(*gdk.Monitor)
		if !ok {
			continue
		}
		g := m.Geometry()
		out = append(out, Monitor{
			Monitor: m,
			Bounds:  image.Rect(g.X(), g.Y(), g.X()+g.Width(), g.Y()+g.Height()),
			Scale:   m.Scale(),
		})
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
