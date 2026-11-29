package pin

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// action is what the window must do after an input changed the controls.
type action int

const (
	actNone action = iota
	actClose
	actCloseMenu
	actCopy
	actSave
)

// controls is the pin's input state, independent of GTK so key and scroll
// handling can be tested without a display.
type controls struct {
	state model
	// opacityOK is false once the desktop reported it cannot change
	// window opacity; the opacity controls are then disabled.
	opacityOK bool
}

func newControls() controls {
	return controls{state: newModel(), opacityOK: true}
}

// key applies a key press; menuOpen tells whether the context menu shows.
func (c *controls) key(k ui.Key, menuOpen bool) action {
	if k.Ctrl() {
		switch k.Val {
		case gdk.KEY_c:
			return actCopy
		case gdk.KEY_s:
			return actSave
		}
		return actNone
	}
	switch k.Val {
	case gdk.KEY_Escape:
		if menuOpen {
			return actCloseMenu
		}
		return actClose
	case gdk.KEY_plus, gdk.KEY_equal, gdk.KEY_KP_Add:
		c.state.zoomBy(1)
	case gdk.KEY_minus, gdk.KEY_KP_Subtract:
		c.state.zoomBy(-1)
	case gdk.KEY_0, gdk.KEY_KP_0:
		c.state.resetZoom()
		c.state.setOpacity(100)
	default:
		if d, ok := digit(k.Val); ok && d > 0 && c.opacityOK {
			c.state.setOpacity(d * 10)
		}
	}
	return actNone
}

// digit returns the value of a 0–9 key on the main row or keypad.
func digit(keyval uint) (int, bool) {
	switch {
	case keyval >= gdk.KEY_0 && keyval <= gdk.KEY_9:
		return int(keyval - gdk.KEY_0), true
	case keyval >= gdk.KEY_KP_0 && keyval <= gdk.KEY_KP_9:
		return int(keyval - gdk.KEY_KP_0), true
	default:
		return 0, false
	}
}

// scroll zooms, or fades with Ctrl held. dy < 0 is scrolling up.
func (c *controls) scroll(dy float64, ctrl bool) {
	if dy == 0 {
		return
	}
	steps := 1
	if dy > 0 {
		steps = -1 // scrolling down shrinks / fades
	}
	if !ctrl {
		c.state.zoomBy(steps)
		return
	}
	if c.opacityOK {
		c.state.opacityBy(steps)
	}
}
