// Package trim is the window for trimming a recording: a preview player, a
// filmstrip timeline and in/out handles.
package trim

import "time"

// MinLength is the shortest clip that can be kept.
const MinLength = 100 * time.Millisecond

// Range is the part of a recording to keep, and the playhead.
type Range struct {
	Duration time.Duration // total length of the recording
	In, Out  time.Duration // kept range, In < Out
	Playhead time.Duration
}

// NewRange keeps the whole recording.
func NewRange(d time.Duration) Range {
	return Range{Duration: d, Out: d}
}

func clampDur(v, lo, hi time.Duration) time.Duration {
	return max(lo, min(v, hi))
}

// SetIn moves the in point, keeping at least MinLength before Out. The
// playhead follows so the preview shows the new start.
func (r Range) SetIn(t time.Duration) Range {
	r.In = clampDur(t, 0, r.Out-MinLength)
	r.Playhead = r.In
	return r
}

// SetOut moves the out point, keeping at least MinLength after In.
func (r Range) SetOut(t time.Duration) Range {
	r.Out = clampDur(t, r.In+MinLength, r.Duration)
	r.Playhead = r.Out
	return r
}

// Seek moves the playhead within the kept range.
func (r Range) Seek(t time.Duration) Range {
	r.Playhead = clampDur(t, r.In, r.Out)
	return r
}

// Step moves the playhead by n frames at fps.
func (r Range) Step(n, fps int) Range {
	if fps <= 0 {
		fps = 30
	}
	return r.Seek(r.Playhead + time.Duration(n)*time.Second/time.Duration(fps))
}

// Changed reports whether anything would be cut.
func (r Range) Changed() bool { return r.In > 0 || r.Out < r.Duration }

// Kept is the length of the kept range.
func (r Range) Kept() time.Duration { return r.Out - r.In }

// timeline maps between times and x positions on a timeline of width
// pixels.
type timeline struct {
	duration time.Duration
	width    int
}

func (tl timeline) x(t time.Duration) int {
	if tl.duration <= 0 {
		return 0
	}
	return int(float64(t) / float64(tl.duration) * float64(tl.width))
}

func (tl timeline) time(x int) time.Duration {
	if tl.width <= 0 {
		return 0
	}
	f := float64(max(0, min(x, tl.width))) / float64(tl.width)
	return time.Duration(f * float64(tl.duration))
}
