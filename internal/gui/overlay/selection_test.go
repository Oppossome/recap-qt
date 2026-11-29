package overlay

import (
	"image"
	"testing"
)

func TestSelectionHandles(t *testing.T) {
	h := SelectionHandles(image.Rect(10, 20, 30, 60))
	if h[handleTopLeft] != image.Pt(10, 20) || h[handleTop] != image.Pt(20, 20) ||
		h[handleRight] != image.Pt(30, 40) || h[handleBottomLeft] != image.Pt(10, 60) {
		t.Fatalf("handles = %v", h)
	}
}

func TestHandleAt(t *testing.T) {
	r := image.Rect(100, 100, 300, 200)
	if got := HandleAt(r, image.Pt(302, 198), 5); got != handleBottomRight {
		t.Errorf("near bottom-right: %d", got)
	}
	if got := HandleAt(r, image.Pt(200, 103), 5); got != handleTop {
		t.Errorf("near top edge midpoint: %d", got)
	}
	if got := HandleAt(r, image.Pt(200, 150), 5); got != -1 {
		t.Errorf("centre: %d", got)
	}
}

func TestResizeSelection(t *testing.T) {
	bounds := image.Rect(0, 0, 1000, 800)
	r := image.Rect(100, 100, 300, 200)
	cases := []struct {
		name string
		h    int
		p    image.Point
		want image.Rectangle
	}{
		{"corner keeps opposite corner", handleBottomRight, image.Pt(400, 350), image.Rect(100, 100, 400, 350)},
		{"edge moves one axis only", handleTop, image.Pt(999, 50), image.Rect(100, 50, 300, 200)},
		{"dragging past anchor flips", handleRight, image.Pt(40, 0), image.Rect(40, 100, 100, 200)},
		{"clamped to bounds", handleTopLeft, image.Pt(-50, -50), image.Rect(0, 0, 300, 200)},
		{"minimum size", handleRight, image.Pt(101, 150), image.Rect(100, 100, 104, 200)},
	}
	for _, c := range cases {
		if got := ResizeSelection(r, c.h, c.p, bounds); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
	// A minimum-size selection squeezed against the image edge grows inward.
	edge := image.Rect(990, 100, 1000, 200)
	if got := ResizeSelection(edge, handleLeft, image.Pt(999, 0), bounds); got != image.Rect(996, 100, 1000, 200) {
		t.Errorf("minimum size at image edge: got %v", got)
	}
}

func TestPlaceToolbar(t *testing.T) {
	win := image.Pt(1920, 1080)
	size := image.Pt(600, 50)
	cases := []struct {
		name string
		sel  image.Rectangle
		want image.Point
	}{
		{"below, centred", image.Rect(700, 200, 1100, 500), image.Pt(600, 508)},
		{"above when no room below", image.Rect(700, 600, 1100, 1060), image.Pt(600, 542)},
		{"inside when no room above or below", image.Rect(0, 0, 1920, 1080), image.Pt(660, 1022)},
		{"clamped to the left edge", image.Rect(0, 100, 100, 200), image.Pt(8, 208)},
		{"clamped to the right edge", image.Rect(1850, 100, 1920, 200), image.Pt(1312, 208)},
	}
	for _, c := range cases {
		if got := placeToolbar(c.sel, size, win, 8); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestMoveSelection(t *testing.T) {
	bounds := image.Rect(0, 0, 1000, 800)
	r := image.Rect(100, 100, 300, 200)
	cases := []struct {
		name string
		d    image.Point
		want image.Rectangle
	}{
		{"moves by delta", image.Pt(50, -20), image.Rect(150, 80, 350, 180)},
		{"stops at the left/top edge", image.Pt(-500, -500), image.Rect(0, 0, 200, 100)},
		{"stops at the right/bottom edge", image.Pt(5000, 5000), image.Rect(800, 700, 1000, 800)},
	}
	for _, c := range cases {
		if got := MoveSelection(r, c.d, bounds); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
