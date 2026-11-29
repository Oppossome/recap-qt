package editor

import (
	"image"

	"gioui.org/f32"

	"github.com/Oppossome/goshot/internal/annotate"
)

// Viewport maps image pixels to window pixels: window = Origin + image*Scale.
type Viewport struct {
	Scale  float64
	Origin annotate.Point
}

// ToImage converts a window position to image pixels.
func (v Viewport) ToImage(p f32.Point) annotate.Point {
	return annotate.Pt((float64(p.X)-v.Origin.X)/v.Scale, (float64(p.Y)-v.Origin.Y)/v.Scale)
}

// ToScreen converts an image position to window pixels.
func (v Viewport) ToScreen(p annotate.Point) annotate.Point {
	return v.Origin.Add(p.Mul(v.Scale))
}

// RectToScreen converts an image rectangle to window pixels.
func (v Viewport) RectToScreen(r annotate.Rect) image.Rectangle {
	return annotate.Rect{Min: v.ToScreen(r.Min), Max: v.ToScreen(r.Max)}.Image()
}
