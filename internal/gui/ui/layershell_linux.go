package ui

/*
#cgo CXXFLAGS: -std=c++17
#cgo pkg-config: Qt6Gui wayland-client
#cgo LDFLAGS: -lLayerShellQtInterface
#include <stdlib.h>
#include "layershell_linux.h"
*/
import "C"

import (
	"image"
	"sync"
	"unsafe"

	qt "github.com/mappu/miqt/qt6"
)

var (
	layerOnce      sync.Once
	layerSupported bool
)

// LayerShellSupported reports whether the compositor supports
// wlr-layer-shell (KDE, wlroots compositors; not GNOME or X11). It must be
// called on the main thread after the QApplication exists.
func LayerShellSupported() bool {
	layerOnce.Do(func() { layerSupported = C.recapqt_layer_supported() != 0 })
	return layerSupported
}

// nativeWindow returns w's QWindow, creating the native window first.
func nativeWindow(w *qt.QWidget) unsafe.Pointer {
	w.WinId()
	return w.WindowHandle().UnsafePointer()
}

func anchorBits(e Edges) C.int {
	var bits C.int
	if e.Top {
		bits |= C.RECAPQT_ANCHOR_TOP
	}
	if e.Bottom {
		bits |= C.RECAPQT_ANCHOR_BOTTOM
	}
	if e.Left {
		bits |= C.RECAPQT_ANCHOR_LEFT
	}
	if e.Right {
		bits |= C.RECAPQT_ANCHOR_RIGHT
	}
	return bits
}

// MakeLayer turns w into a layer-shell surface on the output the user is
// on. It must be called before w is shown, and only when
// LayerShellSupported is true.
func MakeLayer(w *qt.QWidget, o LayerOptions) {
	scope := C.CString(o.Namespace)
	defer C.free(unsafe.Pointer(scope))
	m := o.Margins
	C.recapqt_layer_make(nativeWindow(w), scope, anchorBits(o.Anchor),
		C.int(m.Left), C.int(m.Right), C.int(m.Top), C.int(m.Bottom),
		C.int(o.Keyboard), C.int(o.ExclusiveZone))
}

// SetLayerKeyboard changes whether a layer surface takes keyboard input.
func SetLayerKeyboard(w *qt.QWidget, k Keyboard) {
	C.recapqt_layer_keyboard(nativeWindow(w), C.int(k))
}

// PlaceLayerAt anchors a layer surface's top-left corner at p, in global
// logical pixels, on the output containing p.
func PlaceLayerAt(w *qt.QWidget, p image.Point) {
	m, ok := MonitorAt(p)
	if !ok {
		return
	}
	win := nativeWindow(w)
	C.recapqt_layer_screen(win, m.Screen.UnsafePointer())
	off := p.Sub(m.Bounds.Min)
	C.recapqt_layer_anchor(win, C.RECAPQT_ANCHOR_LEFT|C.RECAPQT_ANCHOR_TOP, C.int(off.X), 0, C.int(off.Y), 0)
}

// SetLayerMargins re-anchors a layer surface made by MakeLayer, for moving
// it after it is shown (such as restacking popups).
func SetLayerMargins(w *qt.QWidget, anchor Edges, m Margins) {
	C.recapqt_layer_anchor(nativeWindow(w), anchorBits(anchor), C.int(m.Left), C.int(m.Right), C.int(m.Top), C.int(m.Bottom))
}
