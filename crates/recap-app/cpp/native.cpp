#include "native.h"

#include <QtCore/QMetaObject>
#include <QtGui/QClipboard>
#include <QtGui/QGuiApplication>
#include <QtGui/QImage>
#include <QtGui/QScreen>

namespace recap {

namespace {
QScreen* screen_at(int32_t index)
{
    const auto screens = QGuiApplication::screens();
    return index >= 0 && index < screens.size() ? screens.at(index) : nullptr;
}
} // namespace

void init_application()
{
    QGuiApplication::setQuitOnLastWindowClosed(false);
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

void quit_when_clipboard_lost()
{
    auto* clipboard = QGuiApplication::clipboard();
    QObject::connect(clipboard, &QClipboard::dataChanged, qApp, [clipboard] {
        if (!clipboard->ownsClipboard()) {
            QCoreApplication::exit(0);
        }
    });
}

} // namespace recap
