package pin

import (
	qt "github.com/mappu/miqt/qt6"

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

// controls is the pin's input state, independent of Qt widgets so key and
// scroll handling can be tested without a display.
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
// Keypad keys arrive with the main-row codes.
func (c *controls) key(k ui.Key, menuOpen bool) action {
	if k.Ctrl() {
		switch k.Code {
		case qt.Key_C:
			return actCopy
		case qt.Key_S:
			return actSave
		}
		return actNone
	}
	switch k.Code {
	case qt.Key_Escape:
		if menuOpen {
			return actCloseMenu
		}
		return actClose
	case qt.Key_Plus, qt.Key_Equal:
		c.state.zoomBy(1)
	case qt.Key_Minus:
		c.state.zoomBy(-1)
	case qt.Key_0:
		c.state.resetZoom()
		c.state.setOpacity(100)
	default:
		if k.Code > qt.Key_0 && k.Code <= qt.Key_9 && c.opacityOK {
			c.state.setOpacity(int(k.Code-qt.Key_0) * 10)
		}
	}
	return actNone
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
