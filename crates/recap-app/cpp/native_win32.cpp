// Window placement on Windows (native.h, docs/03-windows §05): no layer shell, and none
// needed. Apps may place topmost windows anywhere, and Windows keeps chosen windows out of
// every capture. The offscreen test platform gets the plain fallbacks. Also Qt's messages for the
// log file of release builds (§03).

#include "native.h"
#include "native_placement.h"

#include <QtCore/QByteArray>
#include <QtCore/QMetaObject>
#include <QtCore/QtLogging>
#include <QtCore/QVariant>
#include <QtGui/QGuiApplication>
#include <QtGui/QScreen>
#include <QtGui/QWindow>

#define WIN32_LEAN_AND_MEAN
#define NOMINMAX
#include <windows.h>

namespace recap {

using detail::window_named;

namespace {
// Qt's own Windows platform, not offscreen.
bool is_windows()
{
    return QGuiApplication::platformName() == QLatin1String("windows");
}

HWND hwnd(QWindow* window)
{
    return reinterpret_cast<HWND>(window->winId());
}

// Leave the window out of screenshots, recordings and other apps' screen sharing: Quick
// access, History and the overlay. GDI is instant, so without this Quick access could be
// caught by a freeze before it has hidden. Set again on each show, in case Qt made a new
// native window meanwhile. RECAP_CAPTURABLE=1 turns this off, to take screenshots of Recap
// itself (docs/00-screenshots, tests).
void exclude_from_capture(QWindow* window)
{
    if (qEnvironmentVariableIntValue("RECAP_CAPTURABLE") == 1) {
        return;
    }
    SetWindowDisplayAffinity(hwnd(window), WDA_EXCLUDEFROMCAPTURE);
    if (window->property("recapExcluded").toBool()) {
        return;
    }
    window->setProperty("recapExcluded", true);
    QObject::connect(window, &QWindow::visibleChanged, window, [window](bool visible) {
        if (visible) {
            SetWindowDisplayAffinity(hwnd(window), WDA_EXCLUDEFROMCAPTURE);
        }
    });
}

// Raise and activate the window while it is shown and wants the keyboard. Windows lets a
// background process take the foreground only right after the user acted on it: a hotkey,
// a tray click, or a launch that passed its right on (instance.rs). If that right did not
// arrive, the window would show without the keyboard, and Esc would not close it. The user
// did ask for it, so then join the foreground thread's input for a moment and take it, as
// Qt's AlwaysActivateWindow does.
void apply_keyboard(QWindow* window)
{
    if (!window->property("recapKeyboard").toBool() || !window->isVisible()) {
        return;
    }
    window->raise();
    window->requestActivate();
    const HWND h = hwnd(window);
    const HWND foreground = GetForegroundWindow();
    if (foreground == h) {
        return;
    }
    const DWORD theirs = GetWindowThreadProcessId(foreground, nullptr);
    const DWORD ours = GetCurrentThreadId();
    const bool attached = theirs != 0 && theirs != ours && AttachThreadInput(ours, theirs, TRUE);
    SetForegroundWindow(h);
    SetActiveWindow(h);
    if (attached) {
        AttachThreadInput(ours, theirs, FALSE);
    }
}

// Quick access sits in a corner of its screen's work area. It grows upwards as cards are
// added, so it moves with every change of size, screen or work area.
void anchor_to_corner(QWindow* window)
{
    detail::place_in_corner(window, window->property("recapRight").toBool(),
        window->property("recapMargin").toInt());
}

void keep_in_corner(QWindow* window)
{
    if (window->property("recapAnchored").toBool()) {
        return;
    }
    window->setProperty("recapAnchored", true);
    auto again = [window] { anchor_to_corner(window); };
    QObject::connect(window, &QWindow::widthChanged, window, again);
    QObject::connect(window, &QWindow::heightChanged, window, again);
    auto follow_screen = [window, again](QScreen* screen) {
        static const char* key = "recapScreenConnection";
        QObject::disconnect(window->property(key).value<QMetaObject::Connection>());
        if (screen) {
            window->setProperty(key,
                QVariant::fromValue(
                    QObject::connect(screen, &QScreen::availableGeometryChanged, window, again)));
        }
        again();
    };
    QObject::connect(window, &QWindow::screenChanged, window, follow_screen);
    follow_screen(window->screen());
}
} // namespace

bool setup_layer_window(const QString& object_name, bool right, int32_t margin)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
    if (!is_windows()) {
        detail::place_in_corner(window, right, margin);
        return false;
    }
    // Clicks work, but it never takes the keyboard from the app being used.
    window->setFlags(window->flags() | Qt::WindowDoesNotAcceptFocus);
    window->setProperty("recapRight", right);
    window->setProperty("recapMargin", margin);
    exclude_from_capture(window);
    keep_in_corner(window);
    anchor_to_corner(window);
    return false;
}

bool setup_layer_fullscreen(const QString& object_name, bool keyboard, bool active_screen)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
    if (!is_windows()) {
        detail::cover_screen(window);
        return false;
    }
    // A topmost window covering the screen, taskbar included, shown Windowed: Windows may
    // treat a full-screen window as exclusive full screen. Qt::Tool keeps it off the taskbar
    // and out of Alt+Tab.
    window->setFlags(
        window->flags() | Qt::WindowStaysOnTopHint | Qt::FramelessWindowHint | Qt::Tool);
    detail::cover_screen(window);
    window->setProperty("recapKeyboard", keyboard);
    QObject::connect(
        window, &QWindow::visibleChanged, window, [window](bool) { apply_keyboard(window); });
    if (active_screen) {
        detail::follow_pointer(window);
    }
    exclude_from_capture(window);
    return true;
}

void set_layer_keyboard(const QString& object_name, bool keyboard)
{
    QWindow* window = window_named(object_name);
    if (!window || !is_windows()) {
        return;
    }
    window->setProperty("recapKeyboard", keyboard);
    apply_keyboard(window);
}

void set_layer_keyboard_mode(const QString& object_name, int32_t mode)
{
    // No "after a click": the window has the keyboard or not.
    set_layer_keyboard(object_name, mode == 1);
}

void set_input_passthrough(const QString& object_name, bool passthrough)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return;
    }
    if (!is_windows()) {
        detail::mask_passthrough(window, passthrough);
        return;
    }
    // Click-through as a whole. A mask would cut the window away, and changing Qt's window
    // flags could recreate it and end the drag. Qt already made the translucent window
    // layered, which WS_EX_TRANSPARENT needs.
    const HWND h = hwnd(window);
    const LONG_PTR style = GetWindowLongPtrW(h, GWL_EXSTYLE);
    SetWindowLongPtrW(h, GWL_EXSTYLE,
        passthrough ? style | WS_EX_TRANSPARENT : style & ~LONG_PTR(WS_EX_TRANSPARENT));
}

// Pins are plain windows here: Windows honours their position.
bool setup_layer_pinned(const QString& object_name, int32_t x, int32_t y)
{
    if (QWindow* window = window_named(object_name)) {
        detail::place_at(window, x, y);
    }
    return false;
}

bool setup_layer_pin_drag(const QString&)
{
    return false;
}

void move_layer_window(const QString& object_name, int32_t x, int32_t y)
{
    if (QWindow* window = window_named(object_name)) {
        detail::place_at(window, x, y);
    }
}

void log_qt_to_stderr()
{
    qInstallMessageHandler([](QtMsgType type, const QMessageLogContext& context, const QString& text) {
        const QByteArray line = (qFormatLogMessage(type, context, text) + u'\n').toUtf8();
        DWORD written = 0;
        WriteFile(GetStdHandle(STD_ERROR_HANDLE), line.constData(), DWORD(line.size()), &written, nullptr);
    });
}

} // namespace recap
