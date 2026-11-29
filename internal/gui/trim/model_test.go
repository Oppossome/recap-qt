package trim

import (
	"image"
	"testing"
	"time"
)

const s = time.Second

// clip is a 10 second recording at 30 fps.
func clip() Range { return NewRange(300, 30) }

func TestNewRangeKeepsEverything(t *testing.T) {
	r := clip()
	if r.In != 0 || r.Out != 299 || r.Changed() || r.Kept() != 300 || r.KeptTime() != 10*s {
		t.Fatalf("%+v kept %d (%v)", r, r.Kept(), r.KeptTime())
	}
}

func TestInOutClampAndKeepMinimum(t *testing.T) {
	r := clip().SetIn(90).SetOut(209)
	if r.In != 90 || r.Out != 209 || !r.Changed() || r.Kept() != 120 || r.KeptTime() != 4*s {
		t.Fatalf("%+v", r)
	}
	// minFrames at 30 fps is 3: In can go up to Out-2, Out down to In+2.
	if got := r.SetIn(299).In; got != 207 {
		t.Errorf("in past out: %d", got)
	}
	if got := r.SetOut(0).Out; got != 92 {
		t.Errorf("out before in: %d", got)
	}
	if got := r.SetIn(-5).In; got != 0 {
		t.Errorf("negative in: %d", got)
	}
	if got := r.SetOut(999).Out; got != 299 {
		t.Errorf("out past end: %d", got)
	}
	if got := NewRange(5, 15).minFrames(); got != 2 {
		t.Errorf("minFrames at 15fps = %d, want 2", got)
	}
	if got := NewRange(1, 30).minFrames(); got != 1 {
		t.Errorf("minFrames of a 1 frame clip = %d", got)
	}
}

func TestHandlesMovePlayheadToTheirFrame(t *testing.T) {
	r := clip().SetIn(12)
	if r.Playhead != 12 {
		t.Errorf("SetIn playhead = %d, want the first kept frame", r.Playhead)
	}
	r = r.SetOut(87)
	if r.Playhead != 87 {
		t.Errorf("SetOut playhead = %d, want the last kept frame", r.Playhead)
	}
}

func TestSeekAndStepStayInRange(t *testing.T) {
	r := clip().SetIn(60).SetOut(119)
	if got := r.Seek(0).Playhead; got != 60 {
		t.Errorf("seek before in: %d", got)
	}
	if got := r.Seek(90).Step(1).Playhead; got != 91 {
		t.Errorf("step: %d", got)
	}
	if got := r.Step(-1000).Playhead; got != 60 {
		t.Errorf("step past in: %d", got)
	}
	if got := r.Step(1000).Playhead; got != 119 {
		t.Errorf("step past out: %d", got)
	}
}

func TestFrameTimes(t *testing.T) {
	r := clip()
	if got := r.FrameTime(45); got != 1500*time.Millisecond {
		t.Errorf("FrameTime(45) = %v", got)
	}
	// Half a frame before the frame starts, never negative.
	if got, want := r.SeekTime(30), s-s/60; !near(got, want) {
		t.Errorf("SeekTime(30) = %v, want %v", got, want)
	}
	if got := r.SeekTime(0); got != 0 {
		t.Errorf("SeekTime(0) = %v", got)
	}
	r = r.SetIn(29).SetOut(59)
	start, end := r.CutTimes()
	if want := 29*s/30 - s/60; !near(start, want) {
		t.Errorf("cut start %v, want %v", start, want)
	}
	if want := 2*s - s/60; !near(end, want) {
		t.Errorf("cut end %v, want %v", end, want)
	}
}

func TestTimeline(t *testing.T) {
	tl := timeline{frames: 100, width: 500}
	if tl.x(40) != 200 || tl.x(100) != 500 {
		t.Fatalf("x(40)=%d x(100)=%d", tl.x(40), tl.x(100))
	}
	for _, tc := range []struct {
		x               float64
		frame, boundary int
	}{
		{-20, 0, 0},
		{0, 0, 0},
		{202, 40, 40},
		{203, 40, 41}, // past the middle of frame 40: nearer boundary 41
		{499.9, 99, 100},
		{900, 99, 100},
	} {
		if got := tl.frame(tc.x); got != tc.frame {
			t.Errorf("frame(%v) = %d, want %d", tc.x, got, tc.frame)
		}
		if got := tl.boundary(tc.x); got != tc.boundary {
			t.Errorf("boundary(%v) = %d, want %d", tc.x, got, tc.boundary)
		}
	}
}

func TestHandleAt(t *testing.T) {
	tl := timeline{frames: 100, width: 500}
	r := NewRange(100, 30).SetIn(20).SetOut(59) // handles at x=100 and x=300
	for _, tc := range []struct {
		x    int
		want dragTarget
	}{
		{100, dragIn}, {110, dragIn}, {300, dragOut}, {290, dragOut}, {200, dragPlayhead},
	} {
		if got := handleAt(tl, r, tc.x); got != tc.want {
			t.Errorf("handleAt(%d) = %v, want %v", tc.x, got, tc.want)
		}
	}
	// Handles 10px apart: the nearer one wins.
	tight := NewRange(100, 20).SetIn(20).SetOut(21) // x=100 and x=110
	if got := handleAt(tl, tight, 108); got != dragOut {
		t.Errorf("near out = %v", got)
	}
	if got := handleAt(tl, tight, 102); got != dragIn {
		t.Errorf("near in = %v", got)
	}
}

func TestFilmstripTiles(t *testing.T) {
	// 16:9 at 64px tall is a 113.8px tile; 9:16 a 36px one.
	if got := filmstripTiles(image.Pt(1920, 1080), 868); got != 8 {
		t.Errorf("16:9 tiles = %d", got)
	}
	if got := filmstripTiles(image.Pt(1080, 1920), 868); got != 25 {
		t.Errorf("9:16 tiles = %d", got)
	}
}

func TestDecodeSizeAndClock(t *testing.T) {
	if got := decodeSize(image.Pt(2880, 1920)); got != image.Pt(810, 540) {
		t.Errorf("decodeSize = %v", got)
	}
	if got := decodeSize(image.Pt(321, 241)); got != image.Pt(320, 240) {
		t.Errorf("small odd size = %v", got)
	}
	if got := clock(83*s + 466*time.Millisecond); got != "1:23.466" {
		t.Errorf("clock = %q", got)
	}
}

// near reports whether a and b are within a nanosecond of rounding.
func near(a, b time.Duration) bool { return a-b <= 1 && b-a <= 1 }
