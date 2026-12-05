// Small Qt calls that cxx-qt-lib does not wrap: screens, the clipboard, app lifetime.
// Declared to Rust in src/native.rs. GUI thread only.
#pragma once

#include <cstdint>

#include <memory>

#include <QtCore/QRect>
#include <QtCore/QString>
#include <QtGui/QImage>
#include <QtGui/QPainter>

#include "rust/cxx.h"

namespace recap {

// Keep running when the overlay windows hide (Recap quits explicitly) and pin the Qt Quick
// Controls style to Basic. Call before the QML engine is created.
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

// Process lifetime until the daemon exists: quit once the overlay is done, no Quick access
// card is shown and no image of ours is on the clipboard (on Wayland the data lives in
// this process).
void quit_when_idle();
void set_cards_shown(bool shown);
void set_history_shown(bool shown);
// Background work that must finish before quitting (e.g. writing History). Any thread.
void job_started();
void job_finished();
// Our image is on the clipboard: stay until another app takes it.
void hold_clipboard();

// Turn the window named `object_name` into a layer-shell surface in the bottom-left (or
// bottom-right) corner, `margin` px from the edges, without stealing focus. Must run before
// the window is first shown. Returns false where layer shell is unavailable; the window is
// then positioned as a plain window.
bool setup_layer_window(const QString& object_name, bool right, int32_t margin);
// A full-screen layer surface above everything, panels included: the capture overlay (one
// per screen) and the History sheet (for its dim). `keyboard`: takes all keyboard input
// while shown.
// Returns false where layer shell is unavailable (then a plain full-screen window).
bool setup_layer_fullscreen(const QString& object_name, bool keyboard);
// Give or take keyboard input (the overlay screen with the menu or selection has it).
void set_layer_keyboard(const QString& object_name, bool keyboard);
// Let pointer input and drops through the window (drag-out from History) or not.
void set_input_passthrough(const QString& object_name, bool passthrough);

// A thumbnail: `rgba` scaled to cover (0, 0, w, h), cropped around the centre, with
// rounded corners.
void paint_image_cover(QPainter& painter, double w, double h, double radius,
    rust::Slice<const uint8_t> rgba, int32_t width, int32_t height);

// Annotation painting (recap_annotate::Painter over QPainter, src/qt_painter.rs).
// Paths arrive flat: opcode then coordinates (recap_annotate::Path::encode).
void paint_stroke(QPainter& painter, rust::Slice<const double> path, uint32_t argb, double width,
    bool round_cap, double dash_on, double dash_off);
// Even-odd fill.
void paint_fill(QPainter& painter, rust::Slice<const double> path, uint32_t argb);
void paint_text(QPainter& painter, double x, double y, double w, double h, bool centre, double px,
    int32_t weight, rust::Str text, uint32_t argb);
// Nearest-neighbour: pixelate draws a few big pixels.
void paint_image(QPainter& painter, double x, double y, double w, double h,
    rust::Slice<const uint8_t> rgba, int32_t width, int32_t height);
void paint_clip(QPainter& painter, double x, double y, double w, double h);
void paint_scale(QPainter& painter, double s);
void paint_translate(QPainter& painter, double dx, double dy);
// Advance width of one line in the annotation font.
double text_width(rust::Str text, double px, int32_t weight);

// A QPainter drawing straight into an RGBA8 buffer owned by Rust. The buffer must outlive
// the canvas; painting ends when the canvas is destroyed.
struct ImageCanvas {
    ImageCanvas(uint8_t* data, int width, int height);
    QImage image;
    QPainter painter;
};
std::unique_ptr<ImageCanvas> image_canvas_new(rust::Slice<uint8_t> rgba, int32_t width, int32_t height);
QPainter& image_canvas_painter(ImageCanvas& canvas);

} // namespace recap
