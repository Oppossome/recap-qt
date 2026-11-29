// Package trim is the window for trimming a recording: a preview player, a
// filmstrip timeline and in/out handles.
package trim

import (
	"math"
	"time"
)

// Range is the part of a recording to keep and the playhead, in whole
// frames, so cuts land exactly on frame boundaries.
type Range struct {
	Frames int // total frames in the recording
	FPS    int
	// In and Out are the first and last kept frames (both inclusive).
	In, Out  int
	Playhead int
}

// NewRange keeps all frames of a recording at fps.
func NewRange(frames, fps int) Range {
	return Range{Frames: frames, FPS: fps, Out: frames - 1}
}

// minFrames is the shortest clip that can be kept: about 100ms, and at
// least two frames.
func (r Range) minFrames() int { return min(r.Frames, max(2, r.FPS/10)) }

func clampInt(v, lo, hi int) int { return max(lo, min(v, hi)) }

// FrameTime is when frame i starts.
func (r Range) FrameTime(i int) time.Duration {
	return time.Duration(i) * time.Second / time.Duration(r.FPS)
}

// SeekTime is half a frame before frame i starts. ffmpeg's -ss yields the
// first frame at or after the seek time, so this decodes exactly frame i
// whatever rounding the timestamps went through.
func (r Range) SeekTime(i int) time.Duration {
	return max(0, time.Duration(2*i-1)*time.Second/time.Duration(2*r.FPS))
}

// CutTimes are the -ss/-to times that keep exactly frames In..Out: half a
// frame either side of the kept range (-to excludes frames at or after it).
func (r Range) CutTimes() (start, end time.Duration) {
	return r.SeekTime(r.In), r.SeekTime(r.Out + 1)
}

// SetIn moves the first kept frame, keeping at least minFrames. The
// playhead follows so the preview shows the new first frame.
func (r Range) SetIn(i int) Range {
	r.In = clampInt(i, 0, r.Out-r.minFrames()+1)
	r.Playhead = r.In
	return r
}

// SetOut moves the last kept frame, keeping at least minFrames. The
// playhead follows so the preview shows the new last frame.
func (r Range) SetOut(i int) Range {
	r.Out = clampInt(i, r.In+r.minFrames()-1, r.Frames-1)
	r.Playhead = r.Out
	return r
}

// Seek moves the playhead within the kept range.
func (r Range) Seek(i int) Range {
	r.Playhead = clampInt(i, r.In, r.Out)
	return r
}

// Step moves the playhead by n frames.
func (r Range) Step(n int) Range { return r.Seek(r.Playhead + n) }

// Changed reports whether anything would be cut.
func (r Range) Changed() bool { return r.In > 0 || r.Out < r.Frames-1 }

// Kept is the number of kept frames.
func (r Range) Kept() int { return r.Out - r.In + 1 }

// KeptTime is the length of the kept range.
func (r Range) KeptTime() time.Duration { return r.FrameTime(r.Kept()) }

// timeline maps between frames and x positions on a timeline of width
// pixels. Frame i covers [x(i), x(i+1)).
type timeline struct {
	frames int
	width  int
}

// x is the left edge of frame i (x(frames) is the right end).
func (tl timeline) x(i int) int {
	if tl.frames <= 0 {
		return 0
	}
	return int(float64(i) / float64(tl.frames) * float64(tl.width))
}

// frame is the frame under x.
func (tl timeline) frame(x float64) int {
	if tl.width <= 0 || tl.frames <= 0 {
		return 0
	}
	return clampInt(int(math.Floor(x/float64(tl.width)*float64(tl.frames))), 0, tl.frames-1)
}

// boundary is the frame boundary nearest x, from 0 to frames.
func (tl timeline) boundary(x float64) int {
	if tl.width <= 0 || tl.frames <= 0 {
		return 0
	}
	return clampInt(int(math.Round(x/float64(tl.width)*float64(tl.frames))), 0, tl.frames)
}
