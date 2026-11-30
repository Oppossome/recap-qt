package ui

import (
	"fmt"
	"image"
	"image/color"
	"time"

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

// FormatDuration renders d as M:SS, or H:MM:SS from an hour, for
// recording lengths.
func FormatDuration(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// FormatBytes renders a file size such as "2.4 MB", "184 KB" or "12 B".
func FormatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	default:
		return fmt.Sprintf("%d B", n)
	}
}
