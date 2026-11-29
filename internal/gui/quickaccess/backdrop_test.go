package quickaccess

import (
	"image"
	"image/color"
	"testing"
)

func TestBackdropUniformImageIsDimmed(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 300, 20))
	for i := range src.Pix {
		src.Pix[i] = 200
		if i%4 == 3 {
			src.Pix[i] = 0xff
		}
	}
	got := backdrop(src)
	if got.Rect.Dx() != backdropPx || got.Rect.Dy() != backdropPx {
		t.Fatalf("size = %v, want %dx%d", got.Rect.Size(), backdropPx, backdropPx)
	}
	want := color.RGBA{R: 110, G: 110, B: 110, A: 0xff} // 55% of 200
	for _, p := range []image.Point{{0, 0}, {15, 15}, {31, 31}} {
		if c := got.RGBAAt(p.X, p.Y); c != want {
			t.Errorf("pixel %v = %v, want %v", p, c, want)
		}
	}
}

func TestBoxBlurSpreadsAndKeepsEdges(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 9, 9))
	img.SetRGBA(4, 4, color.RGBA{R: 225, A: 225})
	boxBlur(img, 1)
	// A single pixel spreads over its 3×3 neighbourhood: 225/9 = 25.
	if c := img.RGBAAt(3, 5); c.R != 25 || c.A != 25 {
		t.Errorf("neighbour = %v, want R=25 A=25", c)
	}
	if c := img.RGBAAt(0, 0); c != (color.RGBA{}) {
		t.Errorf("far corner = %v, want transparent", c)
	}
}
