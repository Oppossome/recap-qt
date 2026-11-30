package app

import (
	"context"
	"image"
	"log/slog"
	"sync"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/gui/pin"
	"github.com/Oppossome/goshot/internal/ipc"
)

// pinSet tracks the daemon's open pins so they can all be closed.
type pinSet struct {
	mu   sync.Mutex
	open map[int]context.CancelFunc // by slot
}

// add reserves the lowest free slot and returns it with a context that
// closeAll cancels.
func (s *pinSet) add(parent context.Context) (int, context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open = map[int]context.CancelFunc{}
	}
	slot := 0
	for s.open[slot] != nil {
		slot++
	}
	ctx, cancel := context.WithCancel(parent)
	s.open[slot] = cancel
	return slot, ctx
}

func (s *pinSet) remove(slot int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if cancel := s.open[slot]; cancel != nil {
		cancel()
		delete(s.open, slot)
	}
}

// closeAll closes every open pin.
func (s *pinSet) closeAll() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for slot, cancel := range s.open {
		cancel()
		delete(s.open, slot)
	}
}

// count is the number of open pins.
func (s *pinSet) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open)
}

// pin returns a Pinner that opens daemon-owned pins without blocking: the
// capture that created a pin finishes while the pin stays open.
func (d *Daemon) pin(cfg config.Config) Pinner {
	return func(_ context.Context, img *image.RGBA, origin *image.Point) error {
		slot, ctx := d.pins.add(d.ctx)
		go func() {
			defer d.pins.remove(slot)
			stop := startPopupPlacement() // keeps the KWin script loaded
			defer stop()
			err := pin.Show(ctx, img, pin.Options{Slot: slot, Origin: origin, Actions: pinActions(cfg)})
			if err != nil {
				slog.Error("pin window", "err", err)
				notifyError(d.ctx, "Could not pin the capture", err)
			}
		}()
		return nil
	}
}

// captureOptions are the area-capture options for a request.
func (d *Daemon) captureOptions(cfg config.Config, req ipc.Request, onPopup func()) CaptureAreaOptions {
	return CaptureAreaOptions{Config: cfg, ConfigPath: d.cfgPath, NoSave: req.NoSave, Pin: d.pin(cfg), OnPopup: onPopup}
}
