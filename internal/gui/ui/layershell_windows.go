package ui

import (
	"image"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// LayerShellSupported is always false on Windows.
func LayerShellSupported() bool { return false }

// MakeLayer is unavailable on Windows; callers check LayerShellSupported.
func MakeLayer(*gtk.Window, LayerOptions) { panic("layer shell is not supported on Windows") }

// SetLayerKeyboard is unavailable on Windows; callers check LayerShellSupported.
func SetLayerKeyboard(*gtk.Window, Keyboard) { panic("layer shell is not supported on Windows") }

// PlaceLayerAt is unavailable on Windows; callers check LayerShellSupported.
func PlaceLayerAt(*gtk.Window, image.Point) { panic("layer shell is not supported on Windows") }
