#include "native.h"

#include <algorithm>

#include <QtCore/QMetaObject>
#include <QtGui/QClipboard>
#include <QtGui/QFont>
#include <QtGui/QFontMetricsF>
#include <QtGui/QGuiApplication>
#include <QtGui/QPainterPath>
#include <QtGui/QPen>
#include <QtGui/QImage>
#include <QtGui/QScreen>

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
        QStringLiteral("DejaVu Sans"), QStringLiteral("sans-serif") });
    font.setPixelSize(std::max(1, qRound(px)));
    font.setWeight(static_cast<QFont::Weight>(std::clamp(weight, 100, 900)));
    return font;
}

QString from_str(rust::Str s)
{
    return QString::fromUtf8(s.data(), static_cast<qsizetype>(s.size()));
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

} // namespace recap
