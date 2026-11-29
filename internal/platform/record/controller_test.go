package record

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

type fakeSegment struct {
	path            string
	stopped, killed bool
	stopErr         error
}

func (s *fakeSegment) Stop() error { s.stopped = true; return s.stopErr }
func (s *fakeSegment) Kill()       { s.killed = true }

type fakeBackend struct {
	segments []*fakeSegment
	startErr error
	closed   bool
}

func (b *fakeBackend) StartSegment(_ context.Context, path string) (Segment, error) {
	if b.startErr != nil {
		return nil, b.startErr
	}
	if err := os.WriteFile(path, []byte("video"), 0o644); err != nil {
		return nil, err
	}
	s := &fakeSegment{path: path}
	b.segments = append(b.segments, s)
	return s, nil
}

func (b *fakeBackend) Close() error { b.closed = true; return nil }

// durations records the piece durations passed to the last join.
var durations []time.Duration

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func newTest(t *testing.T) (*Controller, *fakeBackend, *clock, *[]string) {
	t.Helper()
	b := &fakeBackend{}
	clk := &clock{t: time.Unix(1000, 0)}
	var joined []string
	durations = nil
	c := New(b, Options{
		Dir: t.TempDir(),
		Now: clk.now,
		Join: func(_ context.Context, pieces []Piece, out string) error {
			joined = nil
			for _, p := range pieces {
				joined = append(joined, p.Path)
				durations = append(durations, p.Duration)
			}
			return os.WriteFile(out, []byte("joined"), 0o644)
		},
	})
	return c, b, clk, &joined
}

func TestPauseResumeStopJoinsSegments(t *testing.T) {
	ctx := context.Background()
	c, b, clk, joined := newTest(t)
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	clk.advance(3 * time.Second)
	if err := c.Pause(); err != nil {
		t.Fatal(err)
	}
	clk.advance(10 * time.Second) // paused time must not count
	if c.Elapsed() != 3*time.Second || c.State() != StatePaused {
		t.Fatalf("paused: elapsed %v state %v", c.Elapsed(), c.State())
	}
	if err := c.Start(ctx); err != nil {
		t.Fatal(err)
	}
	clk.advance(2 * time.Second)
	if c.Elapsed() != 5*time.Second {
		t.Fatalf("recording: elapsed %v", c.Elapsed())
	}
	out, err := c.Stop(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c.State() != StateDone || filepath.Base(out) != "recording.mp4" {
		t.Fatalf("state %v out %q", c.State(), out)
	}
	if len(b.segments) != 2 || !b.segments[0].stopped || !b.segments[1].stopped {
		t.Fatalf("segments not stopped gracefully: %+v", b.segments)
	}
	want := []string{b.segments[0].path, b.segments[1].path}
	if !slices.Equal(durations, []time.Duration{3 * time.Second, 2 * time.Second}) {
		t.Fatalf("piece durations %v, want [3s 2s]", durations)
	}
	if !slices.Equal(*joined, want) {
		t.Fatalf("joined %v, want %v", *joined, want)
	}
	for _, s := range want {
		if _, err := os.Stat(s); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("segment %s not removed after joining", s)
		}
	}
}

func TestStopWhilePausedDoesNotStopTwice(t *testing.T) {
	ctx := context.Background()
	c, b, _, _ := newTest(t)
	_ = c.Start(ctx)
	_ = c.Pause()
	b.segments[0].stopped = false
	if _, err := c.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if b.segments[0].stopped {
		t.Fatal("already-stopped segment stopped again")
	}
}

func TestCancelKillsAndCleansUp(t *testing.T) {
	ctx := context.Background()
	c, b, _, joined := newTest(t)
	_ = c.Start(ctx)
	c.Cancel()
	if !b.segments[0].killed || c.State() != StateCancelled || *joined != nil {
		t.Fatalf("killed %v state %v joined %v", b.segments[0].killed, c.State(), *joined)
	}
	if _, err := os.Stat(b.segments[0].path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("segment file left behind")
	}
}

func TestRestartDiscardsAndStartsOver(t *testing.T) {
	ctx := context.Background()
	c, b, clk, joined := newTest(t)
	_ = c.Start(ctx)
	clk.advance(4 * time.Second)
	if err := c.Restart(ctx); err != nil {
		t.Fatal(err)
	}
	if c.Elapsed() != 0 || c.State() != StateRecording || !b.segments[0].killed {
		t.Fatalf("elapsed %v state %v", c.Elapsed(), c.State())
	}
	clk.advance(time.Second)
	if _, err := c.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	if len(*joined) != 1 || (*joined)[0] != b.segments[1].path {
		t.Fatalf("joined %v", *joined)
	}
}

func TestInvalidTransitions(t *testing.T) {
	ctx := context.Background()
	c, _, _, _ := newTest(t)
	if err := c.Pause(); !errors.Is(err, ErrState) {
		t.Errorf("pause while idle: %v", err)
	}
	if _, err := c.Stop(ctx); !errors.Is(err, ErrState) {
		t.Errorf("stop while idle: %v", err)
	}
	_ = c.Start(ctx)
	if err := c.Start(ctx); !errors.Is(err, ErrState) {
		t.Errorf("start while recording: %v", err)
	}
}

func TestFailures(t *testing.T) {
	ctx := context.Background()
	c, b, _, _ := newTest(t)
	b.startErr = errors.New("no ffmpeg")
	if err := c.Start(ctx); err == nil || c.State() != StateIdle {
		t.Fatalf("start error: %v, state %v", err, c.State())
	}

	c, b, _, _ = newTest(t)
	_ = c.Start(ctx)
	b.segments[0].stopErr = errors.New("ffmpeg crashed")
	if _, err := c.Stop(ctx); err == nil || c.State() != StateFailed {
		t.Fatalf("stop error: %v, state %v", err, c.State())
	}

	c, _, _, _ = newTest(t)
	c.opts.Join = func(context.Context, []Piece, string) error { return errors.New("concat failed") }
	_ = c.Start(ctx)
	if _, err := c.Stop(ctx); err == nil || c.State() != StateFailed {
		t.Fatalf("join error: %v, state %v", err, c.State())
	}
}

func TestEvenRect(t *testing.T) {
	if r, ok := EvenRect(image.Rect(10, 10, 111, 61)); !ok || r != image.Rect(10, 10, 110, 60) {
		t.Fatalf("got %v %v", r, ok)
	}
	if _, ok := EvenRect(image.Rect(0, 0, 1, 1)); ok {
		t.Fatal("1x1 should be rejected")
	}
}
