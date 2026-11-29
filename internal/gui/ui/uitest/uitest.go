// Package uitest helps tests check what cairo drew.
package uitest

import (
	"image"
	"image/color"

	"github.com/diamondburned/gotk4/pkg/cairo"
)

// SurfaceImage copies an ARGB32 image surface into an RGBA image. Call
// s.Flush first.
func SurfaceImage(s *cairo.Surface) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, s.Width(), s.Height()))
	data, stride := s.Data(), s.Stride()
	for y := range s.Height() {
		for x := range s.Width() {
			p := data[y*stride+x*4:]
			img.SetRGBA(x, y, color.RGBA{R: p[2], G: p[1], B: p[0], A: p[3]})
		}
	}
	return img
}
