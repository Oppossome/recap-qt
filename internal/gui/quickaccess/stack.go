package quickaccess

import (
	"slices"
	"time"

	"github.com/Oppossome/goshot/internal/gui/ui"
	"github.com/Oppossome/goshot/internal/platform/placement"
)

// maxPopups is how many popups show at once; a further one closes the
// oldest.
const maxPopups = 3

// hideSettle is how long HideAll waits for the compositor to take hidden
// popups off the screen, so a screen grab right after does not show them.
const hideSettle = 120 * time.Millisecond

// Slot is a popup's place in the stack at the bottom-left corner. The
// stack is ordered by when slots were made, oldest at the bottom. A capture
// keeps one slot across the popups it shows, so a popup closed for Edit…
// or Trim… comes back in the same place.
type Slot struct {
	popup *popup // the popup showing in this slot, if any
}

// stack holds the live slots, oldest first. Main thread only.
var stack struct {
	slots  []*Slot
	hidden bool // HideAll is in effect
}

// NewSlot reserves a place above the current popups. Call Release when
// the capture is done with it. It may be called from any goroutine.
func NewSlot() *Slot {
	return ui.Call(func() *Slot {
		s := &Slot{}
		stack.slots = append(stack.slots, s)
		return s
	})
}

// Release gives the slot up; the popups above move down. It may be called
// from any goroutine, and more than once.
func (s *Slot) Release() {
	ui.Invoke(func() {
		stack.slots = slices.DeleteFunc(stack.slots, func(x *Slot) bool { return x == s })
		restack()
	})
}

// HideAll hides every popup until the returned restore function is
// called, so a new capture does not see them. It waits briefly for the
// compositor when anything was hidden. It must not be called on the main
// thread; call restore once, from any goroutine.
func HideAll() (restore func()) {
	hid := ui.Call(func() bool {
		stack.hidden = true
		any := false
		for _, s := range stack.slots {
			if s.popup != nil && s.popup.win.IsVisible() {
				s.popup.win.Hide()
				any = true
			}
		}
		return any
	})
	if hid {
		time.Sleep(hideSettle)
	}
	return func() {
		ui.Invoke(func() {
			stack.hidden = false
			// Place first: a layer surface takes its margins before it maps.
			restack()
			for _, s := range stack.slots {
				if s.popup != nil && !s.popup.win.IsVisible() {
					s.popup.win.Show()
				}
			}
		})
	}
}

// attach shows p in slot s, closing the oldest popups beyond maxPopups.
func (s *Slot) attach(p *popup) {
	s.popup = p
	var showing []*popup
	for _, x := range stack.slots {
		if x.popup != nil {
			showing = append(showing, x.popup)
		}
	}
	for _, old := range showing[:max(0, len(showing)-maxPopups)] {
		if old != p {
			old.win.Close() // detaches through its close handler
		}
	}
	restack()
}

// detach empties s if it still shows p.
func (s *Slot) detach(p *popup) {
	if s.popup == p {
		s.popup = nil
	}
	restack()
}

// below returns how far above the bottom margin the popup in s sits: the
// heights of the popups under it and the gaps between them, in logical
// pixels, plus its index from the bottom.
func (s *Slot) below() (offset, index int) {
	for _, x := range stack.slots {
		if x == s {
			break
		}
		if x.popup != nil {
			offset += x.popup.win.Height() + placement.PopupGap
			index++
		}
	}
	return offset, index
}

// restack moves every popup to its place, after one appeared, closed or
// changed height.
func restack() {
	if stack.hidden {
		return
	}
	for _, s := range stack.slots {
		if s.popup != nil {
			offset, index := s.below()
			s.popup.place(offset, index)
		}
	}
}
