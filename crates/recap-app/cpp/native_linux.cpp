// Window placement on Linux (native.h): layer-shell surfaces on Wayland, override-redirect
// windows on X11, plain windows where neither is there.

#include "native.h"
#include "native_placement.h"

#include <QtCore/QPointer>
#include <QtCore/QTimer>
#include <QtGui/QGuiApplication>
#include <QtGui/QScreen>
#include <QtGui/QWindow>
#include <QtQuick/QQuickWindow>

#ifdef RECAP_LAYER_SHELL
#include <LayerShellQt/Window>
#endif

namespace recap {

using detail::is_x11;
using detail::window_named;

namespace {
// X11 (architecture §04 › X11): no layer shell, so full-screen surfaces become
// override-redirect windows. The window manager neither places, decorates nor focuses them;
// they take the keyboard with a grab instead.

// The window holding our keyboard grab. Ungrabbing is per client, not per window, so only
// this one may release it.
QPointer<QWindow>& x11_grabber()
{
    static QPointer<QWindow> window;
    return window;
}

void apply_x11_keyboard(QWindow* window, int attempt = 0)
{
    const bool want = window->property("recapKeyboard").toBool() && window->isVisible();
    auto& grabber = x11_grabber();
    if (!want) {
        if (grabber == window) {
            window->setKeyboardGrabEnabled(false);
            grabber = nullptr;
        }
        return;
    }
    window->requestActivate();
    if (window->setKeyboardGrabEnabled(true)) {
        grabber = window;
    } else if (attempt < 5) {
        // Not viewable yet, or another client holds the keyboard for a moment.
        QPointer<QWindow> later(window);
        QTimer::singleShot(40, window, [later, attempt] {
            if (later) {
                apply_x11_keyboard(later, attempt + 1);
            }
        });
    }
}

#ifdef RECAP_LAYER_SHELL
bool is_wayland()
{
    return QGuiApplication::platformName().startsWith(QLatin1String("wayland"));
}

// Put the layer surface on the window's own screen, or with `active` on the screen the
// user is at (the pointer's or focus's, as the compositor decides). Hiding destroys the
// layer surface, so an active-screen window asks the compositor again on each show.
void place_layer(LayerShellQt::Window* layer, QWindow* window, bool active)
{
    if (active) {
        layer->setWantsToBeOnActiveScreen(true);
    } else if (window->screen()) {
        layer->setScreen(window->screen());
    }
}

// Layer-shell state such as keyboard interactivity is double-buffered: the compositor
// applies it with the surface's next commit. A window whose content is not changing never
// commits again, so draw one frame (that is a commit) for it.
void commit_soon(QWindow* window)
{
    if (auto* quick = qobject_cast<QQuickWindow*>(window)) {
        quick->update();
    } else {
        window->requestUpdate();
    }
}

// The layer surface of `window` on Wayland, or null.
LayerShellQt::Window* layer_of(QWindow* window)
{
    return is_wayland() ? LayerShellQt::Window::get(window) : nullptr;
}

void warn_if_shown(QWindow* window, const QString& object_name)
{
    if (window->handle()) {
        // Already shown once: Wayland cannot turn it into a layer surface any more.
        qWarning("recap: %s was shown before it became a layer surface", qPrintable(object_name));
    }
}
#endif
} // namespace

bool setup_layer_window(const QString& object_name, bool right, int32_t margin)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
#ifdef RECAP_LAYER_SHELL
    warn_if_shown(window, object_name);
    if (auto* layer = layer_of(window)) {
        using LayerShellQt::Window;
        layer->setLayer(Window::LayerOverlay);
        layer->setAnchors(Window::Anchors(Window::AnchorBottom)
            | (right ? Window::AnchorRight : Window::AnchorLeft));
        layer->setMargins(QMargins(margin, 0, margin, margin));
        layer->setKeyboardInteractivity(Window::KeyboardInteractivityOnDemand);
        layer->setExclusiveZone(0);
        layer->setScope(object_name);
        // It hides while an overlay is up, so each capture shows it on the current screen.
        place_layer(layer, window, true);
        return true;
    }
#endif
    if (is_x11()) {
        // Clicks work, but it never takes the keyboard from the app being used.
        window->setFlags(window->flags() | Qt::WindowDoesNotAcceptFocus);
    }
    // No layer shell: a plain window in the corner (X11 honours the position; Wayland
    // compositors place it themselves).
    detail::place_in_corner(window, right, margin);
    return false;
}

bool setup_layer_fullscreen(const QString& object_name, bool keyboard, bool active_screen)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
#ifdef RECAP_LAYER_SHELL
    warn_if_shown(window, object_name);
    if (auto* layer = layer_of(window)) {
        using LayerShellQt::Window;
        layer->setLayer(Window::LayerOverlay);
        layer->setAnchors(Window::Anchors(Window::AnchorTop) | Window::AnchorBottom
            | Window::AnchorLeft | Window::AnchorRight);
        layer->setKeyboardInteractivity(keyboard ? Window::KeyboardInteractivityExclusive
                                                 : Window::KeyboardInteractivityNone);
        // Cover panels too: the dim spans the whole screen.
        layer->setExclusiveZone(-1);
        layer->setScope(object_name);
        place_layer(layer, window, active_screen);
        return true;
    }
#endif
    if (is_x11()) {
        // Above everything, panels included, at the screen's full size. The keyboard comes
        // from set_layer_keyboard.
        window->setFlags(window->flags() | Qt::X11BypassWindowManagerHint
            | Qt::WindowStaysOnTopHint | Qt::FramelessWindowHint);
        detail::cover_screen(window);
        window->setProperty("recapKeyboard", keyboard);
        // The keyboard grab follows whether it is shown.
        QObject::connect(window, &QWindow::visibleChanged, window,
            [window](bool) { apply_x11_keyboard(window); });
        if (active_screen) {
            detail::follow_pointer(window);
        }
        return true;
    }
    // No layer shell: a plain full-screen window.
    detail::cover_screen(window);
    return false;
}

void set_layer_keyboard(const QString& object_name, bool keyboard)
{
    set_layer_keyboard_mode(object_name, keyboard ? 1 : 0);
}

void set_layer_keyboard_mode(const QString& object_name, int32_t mode)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return;
    }
    if (is_x11()) {
        // There is no "after a click" without a window manager: only exclusive grabs.
        window->setProperty("recapKeyboard", mode == 1);
        apply_x11_keyboard(window);
        return;
    }
#ifdef RECAP_LAYER_SHELL
    if (auto* layer = layer_of(window)) {
        using LayerShellQt::Window;
        layer->setKeyboardInteractivity(mode == 1 ? Window::KeyboardInteractivityExclusive
                : mode == 2                       ? Window::KeyboardInteractivityOnDemand
                                                  : Window::KeyboardInteractivityNone);
        commit_soon(window);
    }
#else
    Q_UNUSED(mode);
#endif
}

void set_input_passthrough(const QString& object_name, bool passthrough)
{
    if (QWindow* window = window_named(object_name)) {
        detail::mask_passthrough(window, passthrough);
    }
}

bool setup_layer_pinned(const QString& object_name, int32_t x, int32_t y)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
#ifdef RECAP_LAYER_SHELL
    if (auto* layer = layer_of(window)) {
        using LayerShellQt::Window;
        // Above normal windows, below the capture overlay.
        layer->setLayer(Window::LayerTop);
        layer->setAnchors(Window::Anchors(Window::AnchorTop) | Window::AnchorLeft);
        layer->setMargins(QMargins(x, y, 0, 0));
        layer->setKeyboardInteractivity(Window::KeyboardInteractivityNone);
        layer->setExclusiveZone(0);
        layer->setScope(QStringLiteral("recap-pin"));
        place_layer(layer, window, false);
        return true;
    }
#endif
    detail::place_at(window, x, y);
    return false;
}

bool setup_layer_pin_drag(const QString& object_name)
{
#ifdef RECAP_LAYER_SHELL
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
    if (auto* layer = layer_of(window)) {
        using LayerShellQt::Window;
        // Same layer and exclusive zone as the pins, so (0, 0) here is where a pin
        // with zero margins sits.
        layer->setLayer(Window::LayerTop);
        layer->setAnchors(Window::Anchors(Window::AnchorTop) | Window::AnchorBottom
            | Window::AnchorLeft | Window::AnchorRight);
        layer->setKeyboardInteractivity(Window::KeyboardInteractivityNone);
        layer->setExclusiveZone(0);
        layer->setScope(QStringLiteral("recap-pin-drag"));
        place_layer(layer, window, false);
        return true;
    }
#else
    Q_UNUSED(object_name);
#endif
    return false;
}

void move_layer_window(const QString& object_name, int32_t x, int32_t y)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return;
    }
#ifdef RECAP_LAYER_SHELL
    if (auto* layer = layer_of(window)) {
        layer->setMargins(QMargins(x, y, 0, 0));
        window->requestUpdate();
        return;
    }
#endif
    detail::place_at(window, x, y);
}

} // namespace recap
