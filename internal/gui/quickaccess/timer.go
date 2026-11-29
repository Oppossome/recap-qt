// Package quickaccess shows the popup that appears after a capture with
// quick actions (copy, save, ...).
package quickaccess

import "time"

// dismissTimer counts down to auto-dismissal and pauses while the pointer
// hovers the popup.
type dismissTimer struct {
	total     time.Duration
	deadline  time.Time
	remaining time.Duration // valid while paused
	paused    bool
}

func newDismissTimer(now time.Time, total time.Duration) *dismissTimer {
	return &dismissTimer{total: total, deadline: now.Add(total)}
}

func (t *dismissTimer) Pause(now time.Time) {
	if t.paused {
		return
	}
	t.remaining = max(0, t.deadline.Sub(now))
	t.paused = true
}

func (t *dismissTimer) Resume(now time.Time) {
	if !t.paused {
		return
	}
	t.deadline = now.Add(t.remaining)
	t.paused = false
}

// Expired reports whether the popup should close.
func (t *dismissTimer) Expired(now time.Time) bool {
	return !t.paused && !now.Before(t.deadline)
}

// Fraction is the remaining share of the timeout in [0,1].
func (t *dismissTimer) Fraction(now time.Time) float32 {
	left := t.remaining
	if !t.paused {
		left = t.deadline.Sub(now)
	}
	if t.total <= 0 {
		return 0
	}
	return float32(max(0, min(left, t.total))) / float32(t.total)
}

// Deadline is when the next frame must be drawn to dismiss on time; zero
// while paused.
func (t *dismissTimer) Deadline() (time.Time, bool) {
	return t.deadline, !t.paused
}
