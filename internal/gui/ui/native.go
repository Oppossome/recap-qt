package ui

import (
	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/platform/placement"
)

// NativeHandle returns the windowing-system handle of w, creating its
// native window if needed. It must be called on the main thread.
func NativeHandle(w *qt.QWidget) placement.Handle {
	switch qt.QGuiApplication_PlatformName() {
	case "xcb":
		return placement.X11Handle(uint32(w.WinId()))
	case "wayland":
		return placement.WaylandHandle()
	case "windows":
		return placement.Win32Handle(w.WinId())
	default:
		return placement.Handle{}
	}
}
