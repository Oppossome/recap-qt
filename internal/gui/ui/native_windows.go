package ui

// #cgo pkg-config: gtk4 gtk4-win32
// #include <stdint.h>
// #include <gdk/win32/gdkwin32.h>
//
// static uintptr_t goshot_hwnd(uintptr_t s) {
// 	if (!GDK_IS_WIN32_SURFACE((void *)s)) return 0;
// 	return (uintptr_t)gdk_win32_surface_get_handle(GDK_SURFACE((void *)s));
// }
import "C"

import (
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/Oppossome/goshot/internal/platform/placement"
)

// NativeHandle returns the Win32 handle of a realized window. Before the
// window is realized it returns a HandleUnknown handle.
func NativeHandle(w *gtk.Window) placement.Handle {
	surface := w.Surface()
	if surface == nil {
		return placement.Handle{}
	}
	hwnd := C.goshot_hwnd(C.uintptr_t(coreglib.BaseObject(surface).Native()))
	if hwnd == 0 {
		return placement.Handle{}
	}
	return placement.Win32Handle(uintptr(hwnd))
}
