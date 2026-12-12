#pragma once

// Shared by native.cpp and the platform files (native_linux.cpp, native_win32.cpp), which
// implement the window placement half of native.h: layer surfaces, override-redirect
// windows, topmost windows.

#include <QtCore/QString>

class QWindow;

namespace recap::detail {

QWindow* window_named(const QString& object_name);
// Qt runs on X11 (the xcb platform).
bool is_x11();

// Fallbacks where nothing better is there (also the offscreen test platform).
// A plain window in a corner of its screen's work area.
void place_in_corner(QWindow* window, bool right, int margin);
// A plain window covering its screen.
void cover_screen(QWindow* window);
// A plain window at (x, y) logical px of its screen.
void place_at(QWindow* window, int x, int y);
// Pointer input and drops through the window with a mask (on Wayland, the input region).
void mask_passthrough(QWindow* window, bool passthrough);

// Move a full-screen window to the pointer's screen before each show.
void follow_pointer(QWindow* window);

} // namespace recap::detail
