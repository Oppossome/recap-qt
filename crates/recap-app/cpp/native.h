// Small Qt calls that cxx-qt-lib does not wrap: screens, the clipboard, app lifetime.
// Declared to Rust in src/native.rs. GUI thread only.
#pragma once

#include <cstdint>

#include <QtCore/QRect>
#include <QtCore/QString>

#include "rust/cxx.h"

namespace recap {

// Keep running when the overlay windows hide; Recap quits explicitly.
void init_application();
// Ask the event loop to exit with `code` once control returns to it.
void quit_application(int32_t code);

// QGuiApplication::screens(), in the same order Qt.application.screens has in QML.
int32_t screen_count();
int32_t primary_screen();
QString screen_name(int32_t index);
// Logical geometry in the global desktop.
QRect screen_geometry(int32_t index);
double screen_scale(int32_t index);

// Put an RGBA8 image on the clipboard. Qt converts it to PNG (and other formats) when an
// app pastes. Must be called while one of our windows has focus (Wayland needs the serial).
bool set_clipboard_image(rust::Slice<const uint8_t> rgba, int32_t width, int32_t height);
// Quit once another app takes the clipboard: on Wayland the data lives in this process.
void quit_when_clipboard_lost();

} // namespace recap
