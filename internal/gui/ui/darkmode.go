package ui

// #cgo pkg-config: gtk4
// #include <gtk/gtk.h>
//
// // goshot_prefer_dark asks GTK for its dark style. GTK 4.20 replaced
// // gtk-application-prefer-dark-theme with gtk-interface-color-scheme and
// // warns when the old setting is used.
// static void goshot_prefer_dark(void) {
// 	GtkSettings *s = gtk_settings_get_default();
// 	if (s == NULL) return;
// #if GTK_CHECK_VERSION(4, 20, 0)
// 	g_object_set(s, "gtk-interface-color-scheme", GTK_INTERFACE_COLOR_SCHEME_DARK, NULL);
// #else
// 	g_object_set(s, "gtk-application-prefer-dark-theme", TRUE, NULL);
// #endif
// }
import "C"

// preferDark switches GTK's own widgets to their dark style. It must be
// called on the main thread after gtk.Init.
func preferDark() { C.goshot_prefer_dark() }
