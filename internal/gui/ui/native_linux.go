package ui

// #cgo pkg-config: gtk4 gtk4-x11
// #cgo CFLAGS: -Wno-deprecated-declarations
// #include <stdint.h>
// #include <string.h>
// #include <gdk/x11/gdkx.h>
//
// // Wayland surfaces are recognised by their display's type name rather
// // than GDK_IS_WAYLAND_SURFACE: including gdkwayland.h links
// // libwayland-client directly, ahead of libgtk4-layer-shell, which must
// // be loaded first for layer-shell to work.
// static int goshot_surface_kind(uintptr_t s) {
// 	if (GDK_IS_X11_SURFACE((void *)s)) return 1;
// 	GdkDisplay *d = gdk_surface_get_display(GDK_SURFACE((void *)s));
// 	if (d != NULL && strcmp(G_OBJECT_TYPE_NAME(d), "GdkWaylandDisplay") == 0) return 2;
// 	return 0;
// }
//
// // gdk_x11_surface_get_xid is deprecated with the whole X11 backend in
// // GTK 4.24, but remains the only way to reach the X window.
// static unsigned long goshot_x11_xid(uintptr_t s) {
// 	return (unsigned long)gdk_x11_surface_get_xid(GDK_SURFACE((void *)s));
// }
import "C"

import (
	coreglib "github.com/diamondburned/gotk4/pkg/core/glib"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/Oppossome/goshot/internal/platform/placement"
)

// NativeHandle returns the windowing-system handle of a realized window.
// Before the window is realized it returns a HandleUnknown handle.
func NativeHandle(w *gtk.Window) placement.Handle {
	surface := w.Surface()
	if surface == nil {
		return placement.Handle{}
	}
	ptr := C.uintptr_t(coreglib.BaseObject(surface).Native())
	switch C.goshot_surface_kind(ptr) {
	case 1:
		return placement.X11Handle(uint32(C.goshot_x11_xid(ptr)))
	case 2:
		return placement.WaylandHandle()
	default:
		return placement.Handle{}
	}
}
