// Package record records the screen. Each stretch between pauses is
// recorded as its own segment file; stopping joins the segments into one
// MP4. This sidesteps the fact that ffmpeg and gst-launch cannot pause a
// capture cleanly.
package record

import (
	"context"
	"errors"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// State is the recorder's lifecycle state.
type State int

// Recorder states.
const (
	StateIdle State = iota
	StateRecording
	StatePaused
	StateFinalizing
	StateDone
	StateCancelled
	StateFailed
)

func (s State) String() string {
	return [...]string{"idle", "recording", "paused", "finalizing", "done", "cancelled", "failed"}[s]
}

// Segment is one running recording process.
type Segment interface {
	// Stop ends the recording gracefully, waiting until the file is
	// complete and playable.
	Stop() error
	// Kill ends the recording immediately; the file may be unusable.
	Kill()
}

// Backend starts recording segments of a fixed screen region.
type Backend interface {
	// StartSegment begins recording to path.
	StartSegment(ctx context.Context, path string) (Segment, error)
	// Close releases backend resources (e.g. a portal session).
	Close() error
}

// Piece is a recorded segment and how long it was meant to be. Recorders
// keep capturing briefly while they shut down, so files run slightly long;
// joining trims each to Duration.
type Piece struct {
	Path     string
	Duration time.Duration
}

// Joiner combines segments into one output file.
type Joiner func(ctx context.Context, pieces []Piece, out string) error

// Options configures a Controller.
type Options struct {
	// Dir holds segments and the result; it must exist and be empty.
	Dir  string
	Join Joiner
	// Now is the clock (defaults to time.Now); tests inject a fake one.
	Now func() time.Time
}

// ErrState is returned when an operation is not valid in the current state.
var ErrState = errors.New("invalid recorder state for this operation")

// Controller runs one recording through its lifecycle.
type Controller struct {
	backend Backend
	opts    Options

	mu       sync.Mutex
	state    State
	segments []Piece
	current  Segment
	started  time.Time     // start of the current segment
	recorded time.Duration // duration of finished segments
	changes  chan struct{}
}

// New creates a controller for backend. Call Start to begin recording.
func New(backend Backend, opts Options) *Controller {
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Controller{backend: backend, opts: opts, changes: make(chan struct{}, 1)}
}

// Changes signals (without blocking) whenever the state changes.
func (c *Controller) Changes() <-chan struct{} { return c.changes }

func (c *Controller) notify() {
	select {
	case c.changes <- struct{}{}:
	default:
	}
}

// State returns the current state.
func (c *Controller) State() State {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}

// Elapsed is the recorded time so far, excluding pauses.
func (c *Controller) Elapsed() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state == StateRecording {
		return c.recorded + c.opts.Now().Sub(c.started)
	}
	return c.recorded
}

// Start begins recording (from Idle) or resumes it (from Paused).
func (c *Controller) Start(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != StateIdle && c.state != StatePaused {
		return fmt.Errorf("start while %s: %w", c.state, ErrState)
	}
	path := filepath.Join(c.opts.Dir, fmt.Sprintf("seg-%03d.mkv", len(c.segments)))
	// The recorder captures from the moment it launches, before
	// StartSegment returns, so the clock starts now.
	started := c.opts.Now()
	seg, err := c.backend.StartSegment(ctx, path)
	if err != nil {
		return fmt.Errorf("start recording: %w", err)
	}
	c.segments = append(c.segments, Piece{Path: path})
	c.current, c.started, c.state = seg, started, StateRecording
	c.notify()
	return nil
}

// Pause stops the current segment; Start resumes with a new one.
func (c *Controller) Pause() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.state != StateRecording {
		return fmt.Errorf("pause while %s: %w", c.state, ErrState)
	}
	return c.endSegment()
}

// endSegment stops the running segment. Callers hold mu.
func (c *Controller) endSegment() error {
	span := c.opts.Now().Sub(c.started)
	c.recorded += span
	c.segments[len(c.segments)-1].Duration = span
	seg := c.current
	c.current, c.state = nil, StatePaused
	c.notify()
	if err := seg.Stop(); err != nil {
		c.state = StateFailed
		c.notify()
		return fmt.Errorf("stop recording segment: %w", err)
	}
	return nil
}

// Stop finishes the recording and joins the segments into out, which is
// returned.
func (c *Controller) Stop(ctx context.Context) (string, error) {
	c.mu.Lock()
	if c.state != StateRecording && c.state != StatePaused {
		c.mu.Unlock()
		return "", fmt.Errorf("stop while %s: %w", c.state, ErrState)
	}
	if c.state == StateRecording {
		if err := c.endSegment(); err != nil {
			c.mu.Unlock()
			return "", err
		}
	}
	c.state = StateFinalizing
	segments := append([]Piece(nil), c.segments...)
	c.notify()
	c.mu.Unlock()

	out := filepath.Join(c.opts.Dir, "recording.mp4")
	err := c.opts.Join(ctx, segments, out)

	c.mu.Lock()
	defer c.mu.Unlock()
	if err != nil {
		c.state = StateFailed
		c.notify()
		return "", fmt.Errorf("finish recording: %w", err)
	}
	c.removeSegments()
	c.state = StateDone
	c.notify()
	return out, nil
}

// Cancel discards the recording.
func (c *Controller) Cancel() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.current != nil {
		c.current.Kill()
		c.current = nil
	}
	c.removeSegments()
	c.state = StateCancelled
	c.notify()
}

// Restart discards everything recorded so far and starts again.
func (c *Controller) Restart(ctx context.Context) error {
	c.mu.Lock()
	if c.state != StateRecording && c.state != StatePaused {
		c.mu.Unlock()
		return fmt.Errorf("restart while %s: %w", c.state, ErrState)
	}
	if c.current != nil {
		c.current.Kill()
		c.current = nil
	}
	c.removeSegments()
	c.recorded, c.state = 0, StateIdle
	c.mu.Unlock()
	return c.Start(ctx)
}

// removeSegments deletes segment files. Callers hold mu.
func (c *Controller) removeSegments() {
	for _, s := range c.segments {
		_ = os.Remove(s.Path)
	}
	c.segments = nil
}

// Close releases the backend.
func (c *Controller) Close() error {
	if err := c.backend.Close(); err != nil {
		return fmt.Errorf("close recorder: %w", err)
	}
	return nil
}

// EvenRect shrinks r so its width and height are even, as H.264 with
// 4:2:0 chroma requires, and reports whether anything remains.
func EvenRect(r image.Rectangle) (image.Rectangle, bool) {
	r.Max.X -= r.Dx() % 2
	r.Max.Y -= r.Dy() % 2
	return r, r.Dx() >= 2 && r.Dy() >= 2
}

// PixelsPerUnit is how many captured-screen pixels make one compositor
// (logical) unit for backend b, or 0 when the backend does not know. Under
// fractional scaling on Wayland this is the real scale (e.g. 1.7), which
// toolkits that only see the integer buffer scale get wrong.
func PixelsPerUnit(b Backend) float64 {
	if s, ok := b.(interface{ pixelsPerUnit() float64 }); ok {
		return s.pixelsPerUnit()
	}
	return 0
}
