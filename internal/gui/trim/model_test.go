package trim

import (
	"image"
	"testing"
	"time"
)

const s = time.Second

func TestNewRangeKeepsEverything(t *testing.T) {
	r := NewRange(10 * s)
	if r.In != 0 || r.Out != 10*s || r.Changed() || r.Kept() != 10*s {
		t.Fatalf("%+v", r)
	}
}

func TestInOutClampAndKeepMinimum(t *testing.T) {
	r := NewRange(10 * s).SetIn(3 * s).SetOut(7 * s)
	if r.In != 3*s || r.Out != 7*s || !r.Changed() || r.Kept() != 4*s || r.Playhead != 7*s {
		t.Fatalf("%+v", r)
	}
	if got := r.SetIn(9 * s).In; got != 7*s-MinLength {
		t.Errorf("in past out: %v", got)
	}
	if got := r.SetOut(time.Second).Out; got != 3*s+MinLength {
		t.Errorf("out before in: %v", got)
	}
	if got := r.SetIn(-s).In; got != 0 {
		t.Errorf("negative in: %v", got)
	}
	if got := r.SetOut(99 * s).Out; got != 10*s {
		t.Errorf("out past end: %v", got)
	}
}

func TestSeekAndStepStayInRange(t *testing.T) {
	r := NewRange(10 * s).SetIn(2 * s).SetOut(4 * s)
	if got := r.Seek(0).Playhead; got != 2*s {
		t.Errorf("seek before in: %v", got)
	}
	r = r.Seek(3*s).Step(1, 30)
	if want := 3*s + s/30; r.Playhead != want {
		t.Errorf("step: %v, want %v", r.Playhead, want)
	}
	if got := r.Step(-1000, 30).Playhead; got != 2*s {
		t.Errorf("step past in: %v", got)
	}
}

func TestTimeline(t *testing.T) {
	tl := timeline{duration: 10 * s, width: 500}
	if tl.x(4*s) != 200 || tl.time(250) != 5*s || tl.time(-20) != 0 || tl.time(900) != 10*s {
		t.Fatalf("x(4s)=%d time(250)=%v", tl.x(4*s), tl.time(250))
	}
}

func TestDecodeSizeAndClock(t *testing.T) {
	if got := decodeSize(image.Pt(2880, 1920)); got != image.Pt(810, 540) {
		t.Errorf("decodeSize = %v", got)
	}
	if got := decodeSize(image.Pt(321, 241)); got != image.Pt(320, 240) {
		t.Errorf("small odd size = %v", got)
	}
	if got := clock(83*s + 460*time.Millisecond); got != "1:23.5" {
		t.Errorf("clock = %q", got)
	}
}
