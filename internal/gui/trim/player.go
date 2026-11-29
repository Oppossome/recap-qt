package trim

import (
	"context"
	"errors"
	"image"
	"image/draw"
	"io"
	"log/slog"
	"sync"
	"time"

	"github.com/Oppossome/goshot/internal/platform/record"
)

// player decodes frames for the preview: a paced stream while playing, or
// a single frame when scrubbing. The newest request always wins.
type player struct {
	path       string
	size       image.Point // decode size (preview resolution)
	fps        int
	invalidate func()

	mu      sync.Mutex
	frame   *image.RGBA
	pos     time.Duration
	playing bool
	cancel  context.CancelFunc
	gen     int // bumps on every request; stale results are dropped
}

func newPlayer(path string, size image.Point, fps int, invalidate func()) *player {
	return &player{path: path, size: size, fps: fps, invalidate: invalidate}
}

// state returns the latest frame, its position and whether playing.
func (p *player) state() (*image.RGBA, time.Duration, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.frame, p.pos, p.playing
}

// begin cancels any running request and starts a new one.
func (p *player) begin(playing bool) (context.Context, int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel, p.playing = cancel, playing
	p.gen++
	return ctx, p.gen
}

func (p *player) publish(gen int, img *image.RGBA, pos time.Duration) bool {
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

// Play streams frames from 'from', paced in real time, until 'until'.
func (p *player) Play(from, until time.Duration) {
	ctx, gen := p.begin(true)
	go func() {
		defer p.finish(gen)
		st, err := record.OpenStream(ctx, p.path, from, p.size, p.fps)
		if err != nil {
			slog.Error("preview playback", "err", err)
			return
		}
		defer st.Close()
		start := time.Now()
		frameDur := time.Second / time.Duration(p.fps)
		for i := 0; ; i++ {
			img, err := st.Next()
			if err != nil {
				if !errors.Is(err, io.EOF) && ctx.Err() == nil {
					slog.Error("preview playback", "err", err)
				}
				return
			}
			pos := from + time.Duration(i)*frameDur
			if pos >= until {
				p.publish(gen, img, until)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Until(start.Add(time.Duration(i) * frameDur))):
			}
			if !p.publish(gen, img, pos) {
				return
			}
			p.invalidate()
		}
	}()
}

// Show decodes the single frame at t (scrubbing, stepping, pausing).
func (p *player) Show(t time.Duration) {
	ctx, gen := p.begin(false)
	go func() {
		frame, err := record.Frame(ctx, p.path, t)
		if err != nil {
			if ctx.Err() == nil {
				slog.Warn("preview frame", "err", err)
			}
			return
		}
		rgba := image.NewRGBA(frame.Bounds().Sub(frame.Bounds().Min))
		draw.Draw(rgba, rgba.Rect, frame, frame.Bounds().Min, draw.Src)
		if p.publish(gen, rgba, t) {
			p.invalidate()
		}
	}()
}

// Stop halts playback, keeping the current frame.
func (p *player) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.playing = false
	p.gen++
}
