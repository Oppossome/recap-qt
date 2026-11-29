package quickaccess

import (
	"image"
	"time"

	"gioui.org/f32"
)

const (
	// exitIdle is how long the pointer must be still before a position at
	// the window's edge is taken to mean it left.
	exitIdle = 150 * time.Millisecond
	// exitLookahead is how far ahead the last pointer velocity is projected
	// to catch fast exits whose last motion event was well inside.
	exitLookahead = 60 * time.Millisecond
	// maxVelocityGap discards velocities from motion events this far apart.
	maxVelocityGap = 100 * time.Millisecond
)

// hoverTracker tracks whether the pointer is over the popup. Gio reports
// no event when the pointer leaves a window (Wayland, X11 and Windows
// alike), so an exit is inferred: the pointer was last seen at the edge,
// or moving fast enough to leave, and then no more motion arrived.
type hoverTracker struct {
	inside bool
	pos    f32.Point     // last position, window pixels
	vel    f32.Point     // pixels per second
	evtAt  time.Duration // last event's timestamp, for the velocity
	seenAt time.Time     // when the last event was processed
}

// Move records pointer motion at pos. evtTime is the event's timestamp and
// now the frame time.
func (h *hoverTracker) Move(pos f32.Point, evtTime time.Duration, now time.Time) {
	h.vel = f32.Point{}
	if dt := evtTime - h.evtAt; h.inside && dt > 0 && dt <= maxVelocityGap {
		h.vel = pos.Sub(h.pos).Mul(float32(time.Second) / float32(dt))
	}
	h.inside, h.pos, h.evtAt, h.seenAt = true, pos, evtTime, now
}

// Leave records that the pointer left (or Gio cancelled pointer input).
func (h *hoverTracker) Leave() { h.inside = false }

// Hovered reports whether the pointer is over a window of size win. edge is
// the width, in pixels, of the border band where a still pointer counts as
// having left.
func (h *hoverTracker) Hovered(now time.Time, win image.Point, edge float32) bool {
	if !h.inside || now.Sub(h.seenAt) < exitIdle {
		return h.inside
	}
	if h.likelyExited(win, edge) {
		h.inside = false
	}
	return h.inside
}

func (h *hoverTracker) likelyExited(win image.Point, edge float32) bool {
	w, ht := float32(win.X), float32(win.Y)
	p := h.pos
	if p.X < edge || p.Y < edge || p.X > w-edge || p.Y > ht-edge {
		return true
	}
	ahead := p.Add(h.vel.Mul(float32(exitLookahead.Seconds())))
	return ahead.X < 0 || ahead.Y < 0 || ahead.X > w || ahead.Y > ht
}
