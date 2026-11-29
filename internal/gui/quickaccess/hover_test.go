package quickaccess

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
)

func TestHoverTracker(t *testing.T) {
	win := image.Pt(300, 200)
	const edge = 6
	t0 := time.Unix(0, 0)
	ms := func(n int) time.Duration { return time.Duration(n) * time.Millisecond }

	cases := []struct {
		name  string
		moves []f32.Point // one motion event every 10ms
		after time.Duration
		want  bool
	}{
		{"never entered", nil, ms(500), false},
		{"resting in the middle", []f32.Point{f32.Pt(150, 100)}, ms(5000), true},
		{"just moved to the edge", []f32.Point{f32.Pt(150, 100), f32.Pt(297, 100)}, ms(50), true},
		{"stopped at the edge", []f32.Point{f32.Pt(150, 100), f32.Pt(297, 100)}, ms(500), false},
		{"fast exit seen inside", []f32.Point{f32.Pt(200, 100), f32.Pt(240, 100)}, ms(500), false},
		{"slow move stays inside", []f32.Point{f32.Pt(200, 100), f32.Pt(201, 100)}, ms(500), true},
	}
	for _, c := range cases {
		var h hoverTracker
		var last time.Time
		for i, p := range c.moves {
			last = t0.Add(ms(10 * i))
			h.Move(p, ms(10*i), last)
		}
		if got := h.Hovered(last.Add(c.after), win, edge); got != c.want {
			t.Errorf("%s: hovered = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestHoverTrackerLeaveAndReenter(t *testing.T) {
	var h hoverTracker
	now := time.Unix(0, 0)
	h.Move(f32.Pt(10, 10), 0, now)
	h.Leave()
	if h.Hovered(now, image.Pt(100, 100), 4) {
		t.Fatal("hovered after Leave")
	}
	h.Move(f32.Pt(50, 50), time.Second, now)
	if !h.Hovered(now.Add(time.Second), image.Pt(100, 100), 4) {
		t.Fatal("not hovered after re-entering")
	}
}
