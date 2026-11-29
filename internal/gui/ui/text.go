package ui

import (
	"image"
	"image/color"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/pango"
	"github.com/diamondburned/gotk4/pkg/pangocairo"
)

// TextLayout prepares text in the UI font at sizePx logical pixels for
// measuring and drawing with cairo.
func TextLayout(cr *cairo.Context, text string, sizePx int) *pango.Layout {
	l := pangocairo.CreateLayout(cr)
	desc := pango.NewFontDescription()
	desc.SetFamily("sans-serif")
	desc.SetAbsoluteSize(float64(sizePx * pango.SCALE))
	l.SetFontDescription(desc)
	l.SetText(text)
	return l
}

// DrawBadge draws text on a dark rounded background. place receives the
// badge size and returns its top-left corner.
func DrawBadge(cr *cairo.Context, text string, sizePx int, bg color.NRGBA, place func(size image.Point) image.Point) {
	l := TextLayout(cr, text, sizePx)
	w, h := l.PixelSize()
	pad := image.Pt(8, 4)
	size := image.Pt(w, h).Add(pad.Mul(2))
	pos := place(size)
	FillRRect(cr, image.Rectangle{Min: pos, Max: pos.Add(size)}, 4, bg)
	SetColor(cr, Colors().Fg)
	cr.MoveTo(float64(pos.X+pad.X), float64(pos.Y+pad.Y))
	pangocairo.ShowLayout(cr, l)
}
