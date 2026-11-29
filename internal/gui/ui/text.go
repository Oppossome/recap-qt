package ui

import (
	"image"
	"image/color"

	qt "github.com/mappu/miqt/qt6"
)

// Font returns the application font at px pixels. Go's garbage collector
// frees it.
func Font(px int, bold bool) *qt.QFont {
	f := qt.NewQFont()
	f.GoGC()
	f.SetPixelSize(px)
	f.SetBold(bold)
	return f
}

// DrawBadge draws text in a rounded pill of colour bg, with the theme's
// text colour. place receives the pill's size and returns its top-left
// corner, so callers can keep it on screen.
func DrawBadge(p *qt.QPainter, text string, px int, bg color.NRGBA, place func(size image.Point) image.Point) {
	font := Font(px, false)
	m := qt.NewQFontMetrics(font)
	defer m.Delete()
	const padX, padY = 8, 4
	size := image.Pt(m.HorizontalAdvance(text)+2*padX, m.Height()+2*padY)
	at := place(size)
	r := image.Rectangle{Min: at, Max: at.Add(size)}
	FillRRect(p, r, size.Y/2, bg)
	p.Save()
	p.SetFont(font)
	p.SetPen(QColor(Colors().Fg))
	p.DrawText7(r.Min.X, r.Min.Y, r.Dx(), r.Dy(), int(qt.AlignCenter), text)
	p.Restore()
}
