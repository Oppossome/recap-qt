// Small Qt calls that cxx-qt-lib does not wrap: screens, the clipboard, app lifetime.
// Declared to Rust in src/native.rs. GUI thread only.
#pragma once

#include <cstdint>

#include <memory>

#include <QtCore/QRect>
#include <QtCore/QByteArray>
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
// Put plain text on the clipboard (Grab text, Pick colour).
void set_clipboard_text(const QString& text);
// Put a file on the clipboard (recordings and GIFs are copied as files).
void set_clipboard_url(const QString& url);
// Only this rectangle of the window takes pointer input (logical px); an empty one means
// the whole window again. The recording overlay lets everything but its control bar through.
void set_input_region(const QString& object_name, int32_t x, int32_t y, int32_t w, int32_t h);
// X11 only: the window's X id (0 elsewhere, or before it is created) and its device pixel
// ratio. Input shapes are set from Rust (recap_capture::x11): QWindow::setMask on X11 clips
// what is drawn too.
// Qt runs on X11 (the xcb platform).
bool platform_is_x11();
uint32_t x11_window(const QString& object_name, double& device_pixel_ratio);
// Keyboard for a layer surface: 0 none, 1 exclusive, 2 on demand (after a click).
void set_layer_keyboard_mode(const QString& object_name, int32_t mode);

// Process lifetime when not resident (dev runs such as --grab): quit once the overlay is
// done, no Quick access card is shown and no image of ours is on the clipboard (on Wayland
// the data lives in this process).
void quit_when_idle();
// The daemon: never quit because nothing is on screen.
void set_resident(bool resident);
void set_cards_shown(bool shown);
void set_history_shown(bool shown);
// Background work that must finish before quitting (e.g. writing History). Any thread.
void job_started();
void job_finished();
// Our image is on the clipboard: stay until another app takes it.
void hold_clipboard();

// Turn the window named `object_name` into a layer-shell surface in the bottom-left (or
// bottom-right) corner of the active screen, `margin` px from the edges, without stealing
// focus. Must run before the window is first shown. Returns false where layer shell is
// unavailable; the window is then positioned as a plain window.
bool setup_layer_window(const QString& object_name, bool right, int32_t margin);
// A full-screen layer surface above everything, panels included: the capture overlay (one
// per screen) and the History sheet (for its dim). `keyboard`: takes all keyboard input
// while shown. `active_screen`: the compositor picks the screen each time it is shown (the
// one with the pointer or focus); otherwise it stays on the window's own screen.
// Returns false where layer shell is unavailable (then a plain full-screen window).
bool setup_layer_fullscreen(const QString& object_name, bool keyboard, bool active_screen);
// Give or take keyboard input (the overlay screen with the menu or selection has it).
void set_layer_keyboard(const QString& object_name, bool keyboard);
// Let pointer input and drops through the window (drag-out from History) or not.
void set_input_passthrough(const QString& object_name, bool passthrough);
void set_window_mask(const QString& object_name, rust::Slice<const int32_t> rects);
// Windows: Qt's messages go to the process's standard error handle, which the log file of a
// release build replaces (docs/03-windows §03 › Log). Without a console, Qt would otherwise
// send them to the debugger.
void log_qt_to_stderr();
// A pinned image: a layer surface on the window's screen, top-left at (x, y) logical px,
// above normal windows and without keyboard focus. False where layer shell is unavailable
// (then a plain window at that position).
bool setup_layer_pinned(const QString& object_name, int32_t x, int32_t y);
// Move a pinned layer surface (or plain window).
void move_layer_window(const QString& object_name, int32_t x, int32_t y);
// The layer pinned images are drawn in while dragged (PinDragLayer.qml): the whole usable
// area of the window's screen, in the pins' layer and coordinates. The window takes no
// input through Qt::WindowTransparentForInput. False where layer shell is unavailable.
bool setup_layer_pin_drag(const QString& object_name);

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

// Image editor: compose the Beautify background, shadow and image.
void paint_linear_gradient(QPainter& painter, double x, double y, double w, double h, double x0,
    double y0, double x1, double y1, uint32_t argb0, uint32_t argb1);
// Intersect the clip with a path (anti-aliased).
void paint_clip_path(QPainter& painter, rust::Slice<const double> path);
// Draw RGBA8 scaled with smoothing (the base image at any zoom).
void paint_image_smooth(QPainter& painter, double x, double y, double w, double h,
    rust::Slice<const uint8_t> rgba, int32_t width, int32_t height);

// Encode RGBA8 as `format` ("PNG", "JPG"); `quality` 0–100 (JPEG), -1 for the default.
// Empty on failure.
QByteArray encode_image(rust::Slice<const uint8_t> rgba, int32_t width, int32_t height,
    rust::Str format, int32_t quality);
// Load any image Qt can read, as RGBA8. Empty (and 0 × 0) on failure.
QByteArray load_image_rgba(rust::Str path, int32_t& width, int32_t& height);
// The image on the clipboard (Ctrl+V in the editor), as RGBA8. Empty if there is none.
QByteArray clipboard_image_rgba(int32_t& width, int32_t& height);

// Editor windows open (they keep the process alive).
void set_editors_open(int32_t count);

} // namespace recap
