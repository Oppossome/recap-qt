#include "native.h"

#include <algorithm>
#include <cstring>
#include <atomic>

#include <QtCore/QDirIterator>
#include <QtCore/QEvent>
#include <QtCore/QMetaObject>
#include <QtCore/QPointer>
#include <QtCore/QMimeData>
#include <QtCore/QUrl>
#include <QtGui/QClipboard>
#include <QtGui/QCursor>
#include <QtGui/QFont>
#include <QtGui/QFontDatabase>
#include <QtGui/QFontMetricsF>
#include <QtGui/QGuiApplication>
#include <QtGui/QPainterPath>
#include <QtCore/QBuffer>
#include <QtGui/QLinearGradient>
#include <QtGui/QPen>
#include <QtGui/QRegion>
#include <QtGui/QImage>
#include <QtGui/QScreen>
#include <QtGui/QWindow>
#include <QtCore/QTimer>
#include <QtQuick/QQuickWindow>
#include <QtQuickControls2/QQuickStyle>

#ifdef RECAP_LAYER_SHELL
#include <LayerShellQt/Window>
#endif

#ifdef Q_OS_WIN
#define WIN32_LEAN_AND_MEAN
#define NOMINMAX
#include <windows.h>
#endif

namespace recap {

namespace {
QPainterPath build_path(rust::Slice<const double> c)
{
    QPainterPath path;
    path.setFillRule(Qt::OddEvenFill);
    size_t i = 0;
    const size_t n = c.size();
    auto has = [&](size_t k) { return i + k <= n; };
    while (i < n) {
        switch (static_cast<int>(c[i++])) {
        case 0:
            if (!has(2)) return path;
            path.moveTo(c[i], c[i + 1]);
            i += 2;
            break;
        case 1:
            if (!has(2)) return path;
            path.lineTo(c[i], c[i + 1]);
            i += 2;
            break;
        case 2:
            if (!has(4)) return path;
            path.quadTo(c[i], c[i + 1], c[i + 2], c[i + 3]);
            i += 4;
            break;
        case 3:
            if (!has(6)) return path;
            path.cubicTo(c[i], c[i + 1], c[i + 2], c[i + 3], c[i + 4], c[i + 5]);
            i += 6;
            break;
        case 4:
            path.closeSubpath();
            break;
        default:
            return path;
        }
    }
    return path;
}

QFont annotation_font(double px, int32_t weight)
{
    QFont font(QStringList { QStringLiteral("Inter"), QStringLiteral("Noto Sans"),
        QStringLiteral("DejaVu Sans"), QStringLiteral("Segoe UI"), QStringLiteral("sans-serif") });
    font.setPixelSize(std::max(1, qRound(px)));
    font.setWeight(static_cast<QFont::Weight>(std::clamp(weight, 100, 900)));
    return font;
}

QString from_str(rust::Str s)
{
    return QString::fromUtf8(s.data(), static_cast<qsizetype>(s.size()));
}

// Fonts that come with Recap rather than the system: the Windows installer puts Inter and
// JetBrains Mono (Theme.qml) in `fonts` beside the program, and `RECAP_FONTS` names another folder
// (packaging/windows/setup.ps1 sets it for dev builds). Neither is needed where the system has them.
void load_bundled_fonts()
{
    QStringList dirs { QCoreApplication::applicationDirPath() + QStringLiteral("/fonts") };
    const QString extra = qEnvironmentVariable("RECAP_FONTS");
    if (!extra.isEmpty()) {
        dirs << extra;
    }
    for (const QString& dir : dirs) {
        QDirIterator it(dir, { QStringLiteral("*.ttf"), QStringLiteral("*.otf") }, QDir::Files,
            QDirIterator::Subdirectories);
        while (it.hasNext()) {
            const QString file = it.next();
            if (QFontDatabase::addApplicationFont(file) < 0) {
                qWarning("recap: could not load the font %s", qUtf8Printable(file));
            }
        }
    }
}

QScreen* screen_at(int32_t index)
{
    const auto screens = QGuiApplication::screens();
    return index >= 0 && index < screens.size() ? screens.at(index) : nullptr;
}
} // namespace

void init_application()
{
    QGuiApplication::setQuitOnLastWindowClosed(false);
    // Recap draws its own look (Theme.qml) on the Basic style. Pin it: the platform theme
    // would otherwise pick e.g. org.kde.desktop for controls created outside our QML, such as
    // the attached ToolTip, and those print "qmlRegisterType requires absolute URLs".
    QQuickStyle::setStyle(QStringLiteral("Basic"));
    load_bundled_fonts();
}

void quit_application(int32_t code)
{
    QMetaObject::invokeMethod(
        qApp, [code] { QCoreApplication::exit(code); }, Qt::QueuedConnection);
}

int32_t screen_count()
{
    return static_cast<int32_t>(QGuiApplication::screens().size());
}

int32_t primary_screen()
{
    return static_cast<int32_t>(
        std::max<qsizetype>(0, QGuiApplication::screens().indexOf(QGuiApplication::primaryScreen())));
}

QString screen_name(int32_t index)
{
    auto* s = screen_at(index);
    return s ? s->name() : QString();
}

QRect screen_geometry(int32_t index)
{
    auto* s = screen_at(index);
    return s ? s->geometry() : QRect();
}

double screen_scale(int32_t index)
{
    auto* s = screen_at(index);
    return s ? s->devicePixelRatio() : 1.0;
}

bool set_clipboard_image(rust::Slice<const uint8_t> rgba, int32_t width, int32_t height)
{
    if (width <= 0 || height <= 0
        || rgba.size() != static_cast<size_t>(width) * static_cast<size_t>(height) * 4) {
        return false;
    }
    // Deep copy: the clipboard outlives the Rust buffer.
    QImage image(rgba.data(), width, height, width * 4, QImage::Format_RGBA8888);
    QGuiApplication::clipboard()->setImage(image.copy());
    return true;
}

namespace {
// Unless Recap runs as the daemon, the process ends once nothing needs it: the overlay is done,
// no Quick access card is shown and the clipboard holds no image of ours.
struct Lifetime {
    bool resident = false;
    bool quit_requested = false;
    bool cards_shown = false;
    bool history_shown = false;
    int editors = 0;
    // Background work that must finish first (e.g. writing History).
    std::atomic<int> jobs = 0;
    bool clipboard_held = false;
    bool watching_clipboard = false;
};
Lifetime& lifetime()
{
    static Lifetime l;
    return l;
}

void quit_if_idle()
{
    // Queued: state may still change in the same event (a card is added after the overlay
    // closes).
    QMetaObject::invokeMethod(
        qApp,
        [] {
            const auto& l = lifetime();
            if (!l.resident && l.quit_requested && !l.cards_shown && !l.history_shown && l.editors == 0
                && !l.clipboard_held
                && l.jobs == 0) {
                QCoreApplication::exit(0);
            }
        },
        Qt::QueuedConnection);
}
} // namespace

void quit_when_idle()
{
    lifetime().quit_requested = true;
    quit_if_idle();
}

void set_resident(bool resident)
{
    lifetime().resident = resident;
}

void set_history_shown(bool shown)
{
    lifetime().history_shown = shown;
    quit_if_idle();
}

void job_started()
{
    ++lifetime().jobs;
}

void job_finished()
{
    // Any thread: the counter is atomic and the quit check is queued to the GUI thread.
    if (lifetime().jobs.fetch_sub(1) <= 0) {
        lifetime().jobs = 0;
    }
    quit_if_idle();
}

void set_cards_shown(bool shown)
{
    lifetime().cards_shown = shown;
    quit_if_idle();
}

void hold_clipboard()
{
    auto& l = lifetime();
    l.clipboard_held = true;
    if (l.watching_clipboard) {
        return;
    }
    l.watching_clipboard = true;
    auto* clipboard = QGuiApplication::clipboard();
    QObject::connect(clipboard, &QClipboard::dataChanged, qApp, [clipboard] {
        if (!clipboard->ownsClipboard()) {
            lifetime().clipboard_held = false;
            quit_if_idle();
        }
    });
}

namespace {
QWindow* window_named(const QString& object_name)
{
    for (auto* w : QGuiApplication::allWindows()) {
        if (w->objectName() == object_name) {
            return w;
        }
    }
    return nullptr;
}

// X11 (architecture §04 › X11): no layer shell, so full-screen surfaces become
// override-redirect windows. The window manager neither places, decorates nor focuses them;
// they take the keyboard with a grab instead.
bool is_x11()
{
    return QGuiApplication::platformName() == QLatin1String("xcb");
}

// Windows (docs/03-windows §05): no layer shell, and none needed. Apps may place topmost
// windows anywhere, and Windows keeps chosen windows out of every capture.
bool is_windows()
{
    return QGuiApplication::platformName() == QLatin1String("windows");
}

#ifdef Q_OS_WIN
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
void apply_windows_keyboard(QWindow* window)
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
    auto* screen = window->screen();
    if (!screen) {
        return;
    }
    const bool right = window->property("recapRight").toBool();
    const int margin = window->property("recapMargin").toInt();
    const QRect g = screen->availableGeometry();
    const int x = right ? g.right() + 1 - margin - window->width() : g.left() + margin;
    window->setPosition(x, g.bottom() + 1 - margin - window->height());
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
#endif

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

// Moves a full-screen window (History; on X11 override-redirect) to the pointer's screen before
// each show. The Show event comes before the window is mapped, so it never shows on the old
// screen first.
class FollowPointer : public QObject {
public:
    using QObject::QObject;

    bool eventFilter(QObject* watched, QEvent* event) override
    {
        if (event->type() == QEvent::Show) {
            auto* window = static_cast<QWindow*>(watched);
            if (auto* screen = QGuiApplication::screenAt(QCursor::pos())) {
                if (screen != window->screen()) {
                    window->setScreen(screen);
                }
                window->setGeometry(screen->geometry());
            }
        }
        return false;
    }
};

#ifdef RECAP_LAYER_SHELL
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
#endif
} // namespace

bool setup_layer_window(const QString& object_name, bool right, int32_t margin)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
#ifdef RECAP_LAYER_SHELL
    if (window->handle()) {
        // Already shown once: Wayland cannot turn it into a layer surface any more.
        qWarning("recap: %s was shown before it became a layer surface", qPrintable(object_name));
    }
    if (QGuiApplication::platformName().startsWith(QLatin1String("wayland"))) {
        using LayerShellQt::Window;
        auto* layer = Window::get(window);
        if (layer) {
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
    }
#endif
    if (is_x11() || is_windows()) {
        // Clicks work, but it never takes the keyboard from the app being used.
        window->setFlags(window->flags() | Qt::WindowDoesNotAcceptFocus);
    }
#ifdef Q_OS_WIN
    if (is_windows()) {
        window->setProperty("recapRight", right);
        window->setProperty("recapMargin", margin);
        exclude_from_capture(window);
        keep_in_corner(window);
        anchor_to_corner(window);
        return false;
    }
#endif
    // No layer shell: a plain window in the corner (X11 honours the position; Wayland
    // compositors place it themselves).
    if (auto* screen = window->screen()) {
        const QRect g = screen->availableGeometry();
        const int x = right ? g.right() - margin - window->width() : g.left() + margin;
        window->setPosition(x, g.bottom() - margin - window->height());
    }
    return false;
}

bool setup_layer_fullscreen(const QString& object_name, bool keyboard, bool active_screen)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
#ifdef RECAP_LAYER_SHELL
    if (window->handle()) {
        // Already shown once: Wayland cannot turn it into a layer surface any more.
        qWarning("recap: %s was shown before it became a layer surface", qPrintable(object_name));
    }
    if (QGuiApplication::platformName().startsWith(QLatin1String("wayland"))) {
        using LayerShellQt::Window;
        if (auto* layer = Window::get(window)) {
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
    }
#endif
    if (is_x11()) {
        // Above everything, panels included, at the screen's full size. The keyboard comes
        // from set_layer_keyboard.
        window->setFlags(window->flags() | Qt::X11BypassWindowManagerHint
            | Qt::WindowStaysOnTopHint | Qt::FramelessWindowHint);
        if (auto* screen = window->screen()) {
            window->setGeometry(screen->geometry());
        }
        window->setProperty("recapKeyboard", keyboard);
        // The keyboard grab follows whether it is shown.
        QObject::connect(window, &QWindow::visibleChanged, window,
            [window](bool) { apply_x11_keyboard(window); });
        if (active_screen) {
            window->installEventFilter(new FollowPointer(window));
        }
        return true;
    }
#ifdef Q_OS_WIN
    if (is_windows()) {
        // A topmost window covering the screen, taskbar included, shown Windowed: Windows
        // may treat a full-screen window as exclusive full screen. Qt::Tool keeps it off the
        // taskbar and out of Alt+Tab.
        window->setFlags(window->flags() | Qt::WindowStaysOnTopHint | Qt::FramelessWindowHint
            | Qt::Tool);
        if (auto* screen = window->screen()) {
            window->setGeometry(screen->geometry());
        }
        window->setProperty("recapKeyboard", keyboard);
        QObject::connect(window, &QWindow::visibleChanged, window,
            [window](bool) { apply_windows_keyboard(window); });
        if (active_screen) {
            window->installEventFilter(new FollowPointer(window));
        }
        exclude_from_capture(window);
        return true;
    }
#endif
    // No layer shell: a plain full-screen window.
    if (auto* screen = window->screen()) {
        window->setGeometry(screen->geometry());
    }
    return false;
}

#ifdef RECAP_LAYER_SHELL
// Layer-shell state such as keyboard interactivity is double-buffered: the compositor
// applies it with the surface's next commit. A window whose content is not changing never
// commits again, so draw one frame (that is a commit) for it.
static void commit_soon(QWindow* window)
{
    if (auto* quick = qobject_cast<QQuickWindow*>(window)) {
        quick->update();
    } else {
        window->requestUpdate();
    }
}
#endif

void set_layer_keyboard(const QString& object_name, bool keyboard)
{
    if (is_x11()) {
        if (QWindow* window = window_named(object_name)) {
            window->setProperty("recapKeyboard", keyboard);
            apply_x11_keyboard(window);
        }
        return;
    }
#ifdef Q_OS_WIN
    if (is_windows()) {
        if (QWindow* window = window_named(object_name)) {
            window->setProperty("recapKeyboard", keyboard);
            apply_windows_keyboard(window);
        }
        return;
    }
#endif
#ifdef RECAP_LAYER_SHELL
    QWindow* window = window_named(object_name);
    if (!window || !QGuiApplication::platformName().startsWith(QLatin1String("wayland"))) {
        return;
    }
    using LayerShellQt::Window;
    if (auto* layer = Window::get(window)) {
        layer->setKeyboardInteractivity(keyboard ? Window::KeyboardInteractivityExclusive
                                                 : Window::KeyboardInteractivityNone);
        commit_soon(window);
    }
#else
    Q_UNUSED(object_name);
    Q_UNUSED(keyboard);
#endif
}

void set_input_passthrough(const QString& object_name, bool passthrough)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return;
    }
#ifdef Q_OS_WIN
    if (is_windows()) {
        // Click-through as a whole. A mask would cut the window away, and changing Qt's
        // window flags could recreate it and end the drag. Qt already made the translucent
        // window layered, which WS_EX_TRANSPARENT needs.
        const HWND h = hwnd(window);
        const LONG_PTR style = GetWindowLongPtrW(h, GWL_EXSTYLE);
        SetWindowLongPtrW(h, GWL_EXSTYLE,
            passthrough ? style | WS_EX_TRANSPARENT : style & ~LONG_PTR(WS_EX_TRANSPARENT));
        return;
    }
#endif
    // On Wayland the mask is the input region. An empty region means "everything", so
    // keep a single corner pixel: pointer events and drops go to the windows underneath.
    window->setMask(passthrough ? QRegion(0, 0, 1, 1) : QRegion());
}

void set_window_mask(const QString& object_name, rust::Slice<const int32_t> rects)
{
    QWindow* window = window_named(object_name);
    if (!window || QGuiApplication::platformName() == QLatin1String("offscreen")) {
        return;
    }
    // Logical px, flat [x, y, w, h, …]. The window draws and takes clicks only there;
    // no rects: the whole window again.
    QRegion region;
    for (size_t i = 0; i + 3 < rects.size(); i += 4) {
        region += QRect(rects[i], rects[i + 1], rects[i + 2], rects[i + 3]);
    }
    window->setMask(region);
}

void paint_image_cover(QPainter& painter, double w, double h, double radius,
    rust::Slice<const uint8_t> rgba, int32_t width, int32_t height)
{
    if (width <= 0 || height <= 0 || w <= 0 || h <= 0
        || rgba.size() != static_cast<size_t>(width) * static_cast<size_t>(height) * 4) {
        return;
    }
    const QImage image(rgba.data(), width, height, width * 4, QImage::Format_RGBA8888);
    // object-fit: cover: scale to fill, crop the overflow around the centre.
    const double k = std::max(w / width, h / height);
    const double sw = w / k;
    const double sh = h / k;
    const QRectF source((width - sw) / 2, (height - sh) / 2, sw, sh);
    QPainterPath clip;
    clip.addRoundedRect(QRectF(0, 0, w, h), radius, radius);
    painter.save();
    painter.setRenderHint(QPainter::Antialiasing, true);
    painter.setRenderHint(QPainter::SmoothPixmapTransform, true);
    painter.setClipPath(clip);
    painter.drawImage(QRectF(0, 0, w, h), image, source);
    painter.restore();
}

void paint_stroke(QPainter& painter, rust::Slice<const double> path, uint32_t argb, double width,
    bool round_cap, double dash_on, double dash_off)
{
    QPen pen(QColor::fromRgba(argb), width, Qt::SolidLine, round_cap ? Qt::RoundCap : Qt::FlatCap,
        Qt::RoundJoin);
    if (dash_on > 0 && width > 0) {
        // Qt measures dashes in pen widths.
        pen.setDashPattern({ dash_on / width, dash_off / width });
    }
    painter.setRenderHint(QPainter::Antialiasing, true);
    painter.strokePath(build_path(path), pen);
}

void paint_fill(QPainter& painter, rust::Slice<const double> path, uint32_t argb)
{
    painter.setRenderHint(QPainter::Antialiasing, true);
    painter.fillPath(build_path(path), QColor::fromRgba(argb));
}

void paint_text(QPainter& painter, double x, double y, double w, double h, bool centre, double px,
    int32_t weight, rust::Str text, uint32_t argb)
{
    painter.setRenderHint(QPainter::TextAntialiasing, true);
    painter.setFont(annotation_font(px, weight));
    painter.setPen(QColor::fromRgba(argb));
    const int flags = centre ? Qt::AlignCenter : (Qt::AlignLeft | Qt::AlignTop);
    painter.drawText(QRectF(x, y, w, h), flags | Qt::TextSingleLine, from_str(text));
}

void paint_image(QPainter& painter, double x, double y, double w, double h,
    rust::Slice<const uint8_t> rgba, int32_t width, int32_t height)
{
    if (width <= 0 || height <= 0
        || rgba.size() != static_cast<size_t>(width) * static_cast<size_t>(height) * 4) {
        return;
    }
    const QImage image(rgba.data(), width, height, width * 4, QImage::Format_RGBA8888);
    painter.save();
    painter.setRenderHint(QPainter::SmoothPixmapTransform, false);
    painter.drawImage(QRectF(x, y, w, h), image);
    painter.restore();
}

void paint_clip(QPainter& painter, double x, double y, double w, double h)
{
    painter.setClipRect(
        QRectF(x, y, w, h), painter.hasClipping() ? Qt::IntersectClip : Qt::ReplaceClip);
}

void paint_scale(QPainter& painter, double s)
{
    painter.scale(s, s);
}

void paint_translate(QPainter& painter, double dx, double dy)
{
    painter.translate(dx, dy);
}

double text_width(rust::Str text, double px, int32_t weight)
{
    return QFontMetricsF(annotation_font(px, weight)).horizontalAdvance(from_str(text));
}

ImageCanvas::ImageCanvas(uint8_t* data, int width, int height)
    : image(data, width, height, width * 4, QImage::Format_RGBA8888)
    , painter(&image)
{
}

std::unique_ptr<ImageCanvas> image_canvas_new(
    rust::Slice<uint8_t> rgba, int32_t width, int32_t height)
{
    if (width <= 0 || height <= 0
        || rgba.size() != static_cast<size_t>(width) * static_cast<size_t>(height) * 4) {
        return nullptr;
    }
    return std::make_unique<ImageCanvas>(rgba.data(), width, height);
}

QPainter& image_canvas_painter(ImageCanvas& canvas)
{
    return canvas.painter;
}


void paint_linear_gradient(QPainter& painter, double x, double y, double w, double h, double x0,
    double y0, double x1, double y1, uint32_t argb0, uint32_t argb1)
{
    QLinearGradient g(QPointF(x0, y0), QPointF(x1, y1));
    g.setColorAt(0, QColor::fromRgba(argb0));
    g.setColorAt(1, QColor::fromRgba(argb1));
    painter.fillRect(QRectF(x, y, w, h), QBrush(g));
}

void paint_clip_path(QPainter& painter, rust::Slice<const double> path)
{
    painter.setRenderHint(QPainter::Antialiasing, true);
    painter.setClipPath(build_path(path), painter.hasClipping() ? Qt::IntersectClip : Qt::ReplaceClip);
}

void paint_image_smooth(QPainter& painter, double x, double y, double w, double h,
    rust::Slice<const uint8_t> rgba, int32_t width, int32_t height)
{
    if (width <= 0 || height <= 0
        || rgba.size() != static_cast<size_t>(width) * static_cast<size_t>(height) * 4) {
        return;
    }
    const QImage image(rgba.data(), width, height, width * 4, QImage::Format_RGBA8888);
    painter.save();
    painter.setRenderHint(QPainter::SmoothPixmapTransform, true);
    painter.drawImage(QRectF(x, y, w, h), image);
    painter.restore();
}

QByteArray encode_image(rust::Slice<const uint8_t> rgba, int32_t width, int32_t height,
    rust::Str format, int32_t quality)
{
    QByteArray out;
    if (width <= 0 || height <= 0
        || rgba.size() != static_cast<size_t>(width) * static_cast<size_t>(height) * 4) {
        return out;
    }
    QImage image(rgba.data(), width, height, width * 4, QImage::Format_RGBA8888);
    const QByteArray fmt(format.data(), static_cast<qsizetype>(format.size()));
    // JPEG has no alpha: flatten onto white like a browser would.
    if (fmt.compare("JPG", Qt::CaseInsensitive) == 0 || fmt.compare("JPEG", Qt::CaseInsensitive) == 0) {
        QImage flat(width, height, QImage::Format_RGB888);
        flat.fill(Qt::white);
        QPainter p(&flat);
        p.drawImage(0, 0, image);
        p.end();
        image = flat;
    }
    QBuffer buffer(&out);
    buffer.open(QIODevice::WriteOnly);
    if (!image.save(&buffer, fmt.constData(), quality)) {
        out.clear();
    }
    return out;
}

namespace {
QByteArray rgba_bytes(QImage image, int32_t& width, int32_t& height)
{
    if (image.isNull()) {
        width = height = 0;
        return {};
    }
    image = image.convertToFormat(QImage::Format_RGBA8888);
    width = image.width();
    height = image.height();
    QByteArray out;
    out.resize(static_cast<qsizetype>(width) * height * 4);
    for (int y = 0; y < height; ++y) {
        std::memcpy(out.data() + static_cast<qsizetype>(y) * width * 4, image.constScanLine(y),
            static_cast<size_t>(width) * 4);
    }
    return out;
}
} // namespace

QByteArray load_image_rgba(rust::Str path, int32_t& width, int32_t& height)
{
    return rgba_bytes(QImage(from_str(path)), width, height);
}

QByteArray clipboard_image_rgba(int32_t& width, int32_t& height)
{
    return rgba_bytes(QGuiApplication::clipboard()->image(), width, height);
}

void set_editors_open(int32_t count)
{
    lifetime().editors = count;
    quit_if_idle();
}

void set_clipboard_text(const QString& text)
{
    QGuiApplication::clipboard()->setText(text);
}

void set_clipboard_url(const QString& url)
{
    auto* data = new QMimeData;
    data->setUrls({ QUrl(url) });
    QGuiApplication::clipboard()->setMimeData(data);
}

void set_input_region(const QString& object_name, int32_t x, int32_t y, int32_t w, int32_t h)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return;
    }
    // Empty: the whole window takes input again. (The offscreen test platform has no masks.)
    if (QGuiApplication::platformName() == QLatin1String("offscreen")) {
        return;
    }
    window->setMask(w > 0 && h > 0 ? QRegion(x, y, w, h) : QRegion());
}

void set_layer_keyboard_mode(const QString& object_name, int32_t mode)
{
    if (is_x11() || is_windows()) {
        // There is no "after a click" without a window manager: only exclusive grabs.
        set_layer_keyboard(object_name, mode == 1);
        return;
    }
#ifdef RECAP_LAYER_SHELL
    QWindow* window = window_named(object_name);
    if (!window || !QGuiApplication::platformName().startsWith(QLatin1String("wayland"))) {
        return;
    }
    using LayerShellQt::Window;
    if (auto* layer = Window::get(window)) {
        layer->setKeyboardInteractivity(mode == 1 ? Window::KeyboardInteractivityExclusive
                : mode == 2                       ? Window::KeyboardInteractivityOnDemand
                                                  : Window::KeyboardInteractivityNone);
        commit_soon(window);
    }
#else
    Q_UNUSED(object_name);
    Q_UNUSED(mode);
#endif
}

} // namespace recap

namespace recap {

bool setup_layer_pinned(const QString& object_name, int32_t x, int32_t y)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
#ifdef RECAP_LAYER_SHELL
    if (QGuiApplication::platformName().startsWith(QLatin1String("wayland"))) {
        using LayerShellQt::Window;
        if (auto* layer = Window::get(window)) {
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
    }
#endif
    const QPoint origin = window->screen() ? window->screen()->geometry().topLeft() : QPoint();
    window->setPosition(origin + QPoint(x, y));
    return false;
}

bool setup_layer_pin_drag(const QString& object_name)
{
    QWindow* window = window_named(object_name);
    if (!window) {
        return false;
    }
#ifdef RECAP_LAYER_SHELL
    if (QGuiApplication::platformName().startsWith(QLatin1String("wayland"))) {
        using LayerShellQt::Window;
        if (auto* layer = Window::get(window)) {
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
    }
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
    if (QGuiApplication::platformName().startsWith(QLatin1String("wayland"))) {
        if (auto* layer = LayerShellQt::Window::get(window)) {
            layer->setMargins(QMargins(x, y, 0, 0));
            window->requestUpdate();
            return;
        }
    }
#endif
    const QPoint origin = window->screen() ? window->screen()->geometry().topLeft() : QPoint();
    window->setPosition(origin + QPoint(x, y));
}

} // namespace recap

namespace recap {

bool platform_is_x11()
{
    return is_x11();
}

uint32_t x11_window(const QString& object_name, double& device_pixel_ratio)
{
    if (!is_x11()) {
        return 0;
    }
    QWindow* window = window_named(object_name);
    if (!window || !window->handle()) {
        return 0;
    }
    device_pixel_ratio = window->devicePixelRatio();
    return static_cast<uint32_t>(window->winId());
}

} // namespace recap
