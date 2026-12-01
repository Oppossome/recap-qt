package editor

import (
	"image"

	"github.com/Oppossome/recap-qt/internal/annotate"
)

// Viewport maps image pixels to window pixels: window = Origin + image*Scale.
type Viewport struct {
	Scale  float64
	Origin annotate.Point
}

// ToImage converts a window position to image pixels.
func (v Viewport) ToImage(x, y float64) annotate.Point {
	return annotate.Pt((x-v.Origin.X)/v.Scale, (y-v.Origin.Y)/v.Scale)
}

// ToScreen converts an image position to window pixels.
func (v Viewport) ToScreen(p annotate.Point) annotate.Point {
	return v.Origin.Add(p.Mul(v.Scale))
}

// RectToScreen converts an image rectangle to window pixels.
func (v Viewport) RectToScreen(r annotate.Rect) image.Rectangle {
	return annotate.Rect{Min: v.ToScreen(r.Min), Max: v.ToScreen(r.Max)}.Image()
}
