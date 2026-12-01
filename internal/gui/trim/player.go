package trim

import (
	"context"
	"errors"
	"image"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/Oppossome/recap-qt/internal/platform/record"
)

// player decodes frames for the preview: a looping, paced stream while
// playing, or single frames when scrubbing. Positions are frame indices.
type player struct {
	path       string
	size       image.Point // decode size (preview resolution)
	clock      Range       // only its FPS is used, for frame times
	invalidate func()

	ctx   context.Context // cancelled by Close
	close context.CancelFunc

	mu      sync.Mutex
	frame   *image.RGBA
	pos     int
	playing bool
	cancel  context.CancelFunc // stops playback
	gen     int                // bumps when playback starts or stops
	// Scrubbing: one decode runs at a time; while it runs, the newest
	// request waits in pending, so frames keep landing during a drag and
	// the last one asked for always lands last.
	decoding   bool
	pending    int
	hasPending bool
}

func newPlayer(path string, size image.Point, fps int, invalidate func()) *player {
	ctx, cancel := context.WithCancel(context.Background())
	return &player{path: path, size: size, clock: Range{FPS: fps}, invalidate: invalidate, ctx: ctx, close: cancel}
}

// state returns the latest frame, its frame index and whether playing.
func (p *player) state() (*image.RGBA, int, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.frame, p.pos, p.playing
}

// stopLocked halts playback and drops any waiting scrub request.
func (p *player) stopLocked() {
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.playing = false
	p.hasPending = false
	p.gen++
}

// Stop halts playback, keeping the current frame.
func (p *player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.stopLocked()
}

// Close stops everything; the player can't be used afterwards.
func (p *player) Close() {
	p.Stop()
	p.close()
}

// Show decodes frame i (scrubbing, stepping, pausing).
func (p *player) Show(i int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.playing {
		p.stopLocked()
	}
	if p.decoding {
		p.pending, p.hasPending = i, true
		return
	}
	p.decoding = true
	go p.decodeFrom(i)
}

// decodeFrom decodes frame i, then any request that arrived meanwhile.
func (p *player) decodeFrom(i int) {
	for {
		img, err := record.DecodeFrame(p.ctx, p.path, p.clock.SeekTime(i), p.size)
		if err != nil && p.ctx.Err() == nil {
			slog.Warn("preview frame", "frame", i, "err", err)
		}
		p.mu.Lock()
		if err == nil && !p.playing {
			p.frame, p.pos = img, i
		}
		next, more := p.pending, p.hasPending
		p.hasPending = false
		p.decoding = more && p.ctx.Err() == nil
		p.mu.Unlock()
		p.invalidate()
		if !p.decoding {
			return
		}
		i = next
	}
}

// Loop plays frames from..out paced in real time, then in..out over and
// over until stopped.
func (p *player) Loop(in, out, from int) {
	p.mu.Lock()
	p.stopLocked()
	ctx, cancel := context.WithCancel(p.ctx)
	p.cancel, p.playing = cancel, true
	gen := p.gen
	p.mu.Unlock()
	go func() {
		defer p.finish(gen)
		if err := p.loop(ctx, gen, in, out, from); err != nil && ctx.Err() == nil {
			slog.Error("preview playback", "err", err)
		}
	}()
}

func (p *player) loop(ctx context.Context, gen, in, out, from int) error {
	st, err := record.OpenStream(ctx, p.path, p.clock.SeekTime(from), p.size)
	if err != nil {
		return err //nolint:wrapcheck // already contextual
	}
	frameDur := p.clock.FrameTime(1)
	pace := time.Now()
	for i := from; ; {
		// Open the next pass now, so ffmpeg has the first frame ready
		// when this pass ends and the seam plays without a stall.
		next, err := record.OpenStream(ctx, p.path, p.clock.SeekTime(in), p.size)
		if err != nil {
			st.Close()
			return err //nolint:wrapcheck // already contextual
		}
		shown, err := p.playPass(ctx, gen, st, i, out, frameDur, &pace)
		st.Close()
		if err != nil || shown == 0 {
			next.Close()
			return err
		}
		st, i = next, in
	}
}

// playPass publishes frames i..out from st, one per frameDur after *pace.
// It returns how many frames it showed.
func (p *player) playPass(ctx context.Context, gen int, st *record.Stream, i, out int, frameDur time.Duration, pace *time.Time) (int, error) {
	shown := 0
	for ; i <= out; i++ {
		img, err := st.Next()
		if errors.Is(err, io.EOF) {
			return shown, nil
		}
		if err != nil {
			return shown, err //nolint:wrapcheck // already contextual
		}
		// If decoding fell behind, restart the clock instead of rushing
		// frames out to catch up.
		if late := time.Since(*pace); late > 2*frameDur {
			*pace = time.Now()
		}
		select {
		case <-ctx.Done():
			return shown, nil
		case <-time.After(time.Until(*pace)):
		}
		*pace = pace.Add(frameDur)
		if !p.publish(gen, img, i) {
			return shown, nil
		}
		shown++
		p.invalidate()
	}
	return shown, nil
}

func (p *player) publish(gen int, img *image.RGBA, pos int) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.gen {
		return false
	}
	p.frame, p.pos = img, pos
	return true
}

func (p *player) finish(gen int) {
	p.mu.Lock()
	if gen == p.gen {
		p.playing = false
	}
	p.mu.Unlock()
	p.invalidate()
}
