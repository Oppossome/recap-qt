package quickaccess

import (
	"testing"
	"time"
)

func TestDismissTimerPausesWhileHovered(t *testing.T) {
	t0 := time.Unix(1000, 0)
	tm := newDismissTimer(t0, 10*time.Second)

	if tm.Expired(t0.Add(9 * time.Second)) {
		t.Fatal("expired too early")
	}
	tm.Pause(t0.Add(4 * time.Second)) // 6s left
	if tm.Expired(t0.Add(60 * time.Second)) {
		t.Fatal("must not expire while paused")
	}
	if f := tm.Fraction(t0.Add(60 * time.Second)); f != 0.6 {
		t.Fatalf("fraction while paused = %v", f)
	}
	if _, ok := tm.Deadline(); ok {
		t.Fatal("no deadline while paused")
	}

	tm.Resume(t0.Add(20 * time.Second)) // new deadline t0+26s
	if tm.Expired(t0.Add(25 * time.Second)) {
		t.Fatal("expired too early after resume")
	}
	if !tm.Expired(t0.Add(26 * time.Second)) {
		t.Fatal("should expire at resumed deadline")
	}
	if d, ok := tm.Deadline(); !ok || !d.Equal(t0.Add(26*time.Second)) {
		t.Fatalf("deadline = %v %v", d, ok)
	}
}

func TestDismissTimerDoublePauseResumeIsIdempotent(t *testing.T) {
	t0 := time.Unix(0, 0)
	tm := newDismissTimer(t0, 10*time.Second)
	tm.Pause(t0.Add(2 * time.Second))
	tm.Pause(t0.Add(5 * time.Second)) // ignored
	tm.Resume(t0.Add(10 * time.Second))
	tm.Resume(t0.Add(15 * time.Second)) // ignored
	if !tm.Expired(t0.Add(18*time.Second)) || tm.Expired(t0.Add(17*time.Second)) {
		t.Fatal("expected deadline at 18s")
	}
}

func TestFitSize(t *testing.T) {
	cases := []struct {
		src, box, want [2]int
	}{
		{[2]int{2000, 1000}, [2]int{600, 340}, [2]int{600, 300}},
		{[2]int{500, 1000}, [2]int{600, 340}, [2]int{170, 340}},
		{[2]int{100, 50}, [2]int{600, 340}, [2]int{100, 50}}, // never upscale
		{[2]int{5000, 1}, [2]int{600, 340}, [2]int{600, 1}},  // at least 1px
	}
	for _, c := range cases {
		w, h := fitSize(c.src[0], c.src[1], c.box[0], c.box[1])
		if w != c.want[0] || h != c.want[1] {
			t.Errorf("fit %v in %v = %dx%d, want %v", c.src, c.box, w, h, c.want)
		}
	}
}

func TestCardHeightDp(t *testing.T) {
	cases := []struct{ w, h, want int }{
		{1600, 900, 162},  // 16:9 at 288dp wide
		{1000, 1000, 288}, // square clamps to max
		{3000, 200, 138},  // very wide: tall enough for the actions
		{0, 10, 138},      // degenerate input
	}
	for _, c := range cases {
		if got := cardHeightDp(c.w, c.h); got != c.want {
			t.Errorf("cardHeightDp(%d,%d) = %d, want %d", c.w, c.h, got, c.want)
		}
	}
}
