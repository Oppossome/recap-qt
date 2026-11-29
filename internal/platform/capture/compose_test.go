package capture

import (
	"image"
	"image/color"
	"testing"
)

func solid(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestComposeEmpty(t *testing.T) {
	if _, _, err := Compose(nil); err == nil {
		t.Fatal("expected error for empty input")
	}
}

func TestComposeSideBySideWithOffset(t *testing.T) {
	red := color.RGBA{255, 0, 0, 255}
	blue := color.RGBA{0, 0, 255, 255}
	shots := []Shot{
		// Left screen sits at negative coordinates and is shorter.
		{Name: "left", Bounds: image.Rect(-100, 20, 0, 80), Image: solid(100, 60, red)},
		{Name: "right", Bounds: image.Rect(0, 0, 200, 100), Image: solid(200, 100, blue)},
	}
	img, union, err := Compose(shots)
	if err != nil {
		t.Fatal(err)
	}
	if want := image.Rect(-100, 0, 200, 100); union != want {
		t.Fatalf("union = %v, want %v", union, want)
	}
	if got := img.Bounds(); got != image.Rect(0, 0, 300, 100) {
		t.Fatalf("image bounds = %v", got)
	}
	cases := []struct {
		x, y int
		want color.RGBA
	}{
		{0, 20, red},
		{99, 79, red},
		{0, 0, color.RGBA{}}, // gap above the left screen
		{100, 0, blue},
		{299, 99, blue},
	}
	for _, c := range cases {
		if got := img.RGBAAt(c.x, c.y); got != c.want {
			t.Errorf("pixel (%d,%d) = %v, want %v", c.x, c.y, got, c.want)
		}
	}
}

func TestComposeSingleShotReturnsSameImage(t *testing.T) {
	img := solid(10, 10, color.RGBA{1, 2, 3, 255})
	out, union, err := Compose([]Shot{{Bounds: image.Rect(5, 5, 15, 15), Image: img}})
	if err != nil {
		t.Fatal(err)
	}
	if out != img || union != image.Rect(5, 5, 15, 15) {
		t.Fatalf("unexpected result: same=%v union=%v", out == img, union)
	}
}
