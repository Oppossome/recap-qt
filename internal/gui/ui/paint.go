package ui

import (
	"image"
	"image/color"
	"math"
	"time"

	qt "github.com/mappu/miqt/qt6"
)

// Colours for marks drawn over screenshots and colour swatches, which
// must read on any content rather than follow the theme.
var (
	// Dim darkens the screen around a selection.
	Dim = color.NRGBA{A: 0x78}
	// White draws handle centres, colour markers and the like.
	White = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

// QColor converts c to a QColor. Go's garbage collector frees it.
func QColor(c color.NRGBA) *qt.QColor {
	q := qt.NewQColor11(int(c.R), int(c.G), int(c.B), int(c.A))
	q.GoGC()
	return q
}

// NRGBA converts a QColor to color.NRGBA.
func NRGBA(c *qt.QColor) color.NRGBA {
	return color.NRGBA{R: uint8(c.Red()), G: uint8(c.Green()), B: uint8(c.Blue()), A: uint8(c.Alpha())}
}

// NewPainter starts painting on w with antialiasing on. Call End when
// done; Go's garbage collector frees the painter.
func NewPainter(w *qt.QWidget) *qt.QPainter {
	p := qt.NewQPainter2(w.QPaintDevice)
	p.GoGC()
	p.SetRenderHint(qt.QPainter__Antialiasing)
	return p
}

// fillPath paints path with c and no outline.
func fillPath(p *qt.QPainter, path *qt.QPainterPath, c color.NRGBA) {
	brush := qt.NewQBrush3(QColor(c))
	defer brush.Delete()
	p.FillPath(path, brush)
}

// FillRect paints r with c.
func FillRect(p *qt.QPainter, r image.Rectangle, c color.NRGBA) {
	if r.Empty() {
		return
	}
	p.FillRect4(QRectF(r), QColor(c))
}

// RRectPath returns a rounded rectangle path. radius is clamped to half
// the shorter side. Go's garbage collector frees it.
func RRectPath(x, y, w, h, radius float64) *qt.QPainterPath {
	radius = math.Max(0, math.Min(radius, math.Min(w, h)/2))
	path := qt.NewQPainterPath()
	path.GoGC()
	path.AddRoundedRect2(x, y, w, h, radius, radius)
	return path
}

// FillRRect paints a rounded rectangle.
func FillRRect(p *qt.QPainter, r image.Rectangle, radius int, c color.NRGBA) {
	if r.Empty() {
		return
	}
	fillPath(p, RRectPath(float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()), float64(radius)), c)
}

// StrokeRRect draws a 1px outline along the inside of the rounded
// rectangle r.
func StrokeRRect(p *qt.QPainter, r image.Rectangle, radius int, c color.NRGBA) {
	if r.Empty() {
		return
	}
	p.Save()
	p.SetPen(QColor(c))
	p.SetBrushWithStyle(qt.NoBrush)
	p.DrawPath(RRectPath(float64(r.Min.X)+0.5, float64(r.Min.Y)+0.5, float64(r.Dx())-1, float64(r.Dy())-1, float64(radius)))
	p.Restore()
}

// StrokeRect draws a border of the given width inside r.
func StrokeRect(p *qt.QPainter, r image.Rectangle, width int, c color.NRGBA) {
	FillRect(p, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+width), c)
	FillRect(p, image.Rect(r.Min.X, r.Max.Y-width, r.Max.X, r.Max.Y), c)
	FillRect(p, image.Rect(r.Min.X, r.Min.Y, r.Min.X+width, r.Max.Y), c)
	FillRect(p, image.Rect(r.Max.X-width, r.Min.Y, r.Max.X, r.Max.Y), c)
}

// DimOutside darkens everything in area except hole.
func DimOutside(p *qt.QPainter, area, hole image.Rectangle, c color.NRGBA) {
	hole = hole.Intersect(area)
	if hole.Empty() {
		FillRect(p, area, c)
		return
	}
	FillRect(p, image.Rect(area.Min.X, area.Min.Y, area.Max.X, hole.Min.Y), c)
	FillRect(p, image.Rect(area.Min.X, hole.Max.Y, area.Max.X, area.Max.Y), c)
	FillRect(p, image.Rect(area.Min.X, hole.Min.Y, hole.Min.X, hole.Max.Y), c)
	FillRect(p, image.Rect(hole.Max.X, hole.Min.Y, area.Max.X, hole.Max.Y), c)
}

// ClipRRect saves p's state and clips to the rounded rectangle r; pair it
// with p.Restore().
func ClipRRect(p *qt.QPainter, r image.Rectangle, radius float64) {
	p.Save()
	p.SetClipPath(RRectPath(float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()), radius))
}

// FillCircle paints a disc of radius r centred on (x, y).
func FillCircle(p *qt.QPainter, x, y, r float64, c color.NRGBA) {
	path := qt.NewQPainterPath()
	defer path.Delete()
	path.AddEllipse2(x-r, y-r, 2*r, 2*r)
	fillPath(p, path, c)
}

// PaintSpinner draws a busy spinner in r: a 270° arc in c that turns once
// every 900 ms. Repaint it on a timer to animate it.
func PaintSpinner(p *qt.QPainter, r image.Rectangle, c color.NRGBA) {
	pen := qt.NewQPen3(QColor(c))
	defer pen.Delete()
	pen.SetWidthF(2)
	pen.SetCapStyle(qt.RoundCap)
	p.Save()
	p.SetPenWithPen(pen)
	// Qt angles are in sixteenths of a degree.
	start := int(time.Now().UnixMilli()%900) * 360 * 16 / 900
	p.DrawArc3(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), -start, 270*16)
	p.Restore()
}
