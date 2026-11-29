package ui

import (
	"image"
	"image/color"
	"testing"

	"github.com/Oppossome/goshot/internal/gui/ui/uitest"
)

func TestSurfaceRoundTrip(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	src.SetRGBA(0, 0, color.RGBA{R: 0xff, A: 0xff})
	src.SetRGBA(1, 0, color.RGBA{G: 0x80, A: 0x80})
	src.SetRGBA(2, 1, color.RGBA{B: 0x10, G: 0x20, R: 0x30, A: 0x40})

	got := uitest.SurfaceImage(Surface(src))
	for y := range 2 {
		for x := range 3 {
			if g, w := got.RGBAAt(x, y), src.RGBAAt(x, y); g != w {
				t.Errorf("pixel (%d,%d) = %v, want %v", x, y, g, w)
			}
		}
	}
}

func TestSurfaceOfSubImage(t *testing.T) {
	full := image.NewRGBA(image.Rect(0, 0, 10, 10))
	full.SetRGBA(5, 6, color.RGBA{R: 0xff, A: 0xff})
	sub, ok := full.SubImage(image.Rect(4, 4, 8, 8)).(*image.RGBA)
	if !ok {
		t.Fatal("SubImage is not *image.RGBA")
	}

	s := Surface(sub)
	if s.Width() != 4 || s.Height() != 4 {
		t.Fatalf("size = %dx%d, want 4x4", s.Width(), s.Height())
	}
	if c := uitest.SurfaceImage(s).RGBAAt(1, 2); c != (color.RGBA{R: 0xff, A: 0xff}) {
		t.Errorf("pixel (1,2) = %v, want red", c)
	}
}
