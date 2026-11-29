package editor

import (
	"image"
	"math"
	"testing"

	"gioui.org/f32"

	"github.com/Oppossome/goshot/internal/annotate"
)

func near(a, b annotate.Point) bool { return math.Abs(a.X-b.X) < 1e-6 && math.Abs(a.Y-b.Y) < 1e-6 }

func TestViewportRoundTrip(t *testing.T) {
	v := Viewport{Scale: 0.5, Origin: pt(-30, 40)}
	p := pt(123, 456)
	s := v.ToScreen(p)
	if !near(s, pt(31.5, 268)) {
		t.Fatalf("to screen = %v", s)
	}
	if back := v.ToImage(f32.Pt(float32(s.X), float32(s.Y))); !near(back, p) {
		t.Fatalf("round trip %v -> %v", p, back)
	}
}

func TestViewportRectToScreen(t *testing.T) {
	v := Viewport{Scale: 2, Origin: pt(10, 0)}
	got := v.RectToScreen(annotate.RectFromPoints(pt(1, 1), pt(5, 3)))
	if want := image.Rect(12, 2, 20, 6); got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}
