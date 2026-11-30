package ui

import (
	"image"

	qt "github.com/mappu/miqt/qt6"
)

// LayerShellSupported reports false: Windows has no layer shell.
func LayerShellSupported() bool { return false }

// MakeLayer panics: callers must check LayerShellSupported first.
func MakeLayer(*qt.QWidget, LayerOptions) { panic("ui: layer shell is not supported on Windows") }

// SetLayerKeyboard panics: callers must check LayerShellSupported first.
func SetLayerKeyboard(*qt.QWidget, Keyboard) {
	panic("ui: layer shell is not supported on Windows")
}

// PlaceLayerAt panics: callers must check LayerShellSupported first.
func PlaceLayerAt(*qt.QWidget, image.Point) { panic("ui: layer shell is not supported on Windows") }

// SetLayerMargins panics: callers must check LayerShellSupported first.
func SetLayerMargins(*qt.QWidget, Edges, Margins) {
	panic("ui: layer shell is not supported on Windows")
}
