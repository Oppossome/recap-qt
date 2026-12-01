package quickaccess

import (
	"context"
	"image"
	"testing"
	"time"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/platform/placement"
)

// showIn opens a popup for a small capture in slot s. It must be called
// on the main thread.
func showIn(s *Slot) *popup {
	img := image.NewRGBA(image.Rect(0, 0, 160, 100))
	thumb := thumbnail(img)
	return newPopup(context.Background(), Item{Image: img}, Options{Slot: s, Timeout: time.Minute}, Actions{}, thumb, backdrop(thumb))
}

func TestStack(t *testing.T) {
	slots := []*Slot{NewSlot(), NewSlot(), NewSlot(), NewSlot()}
	defer func() {
		for _, s := range slots {
			s.Release()
		}
	}()
	var popups []*popup
	ui.Invoke(func() {
		for _, s := range slots {
			popups = append(popups, showIn(s))
		}
	})
	step := ui.Call(func() int { return popups[1].win.Height() + placement.PopupGap })

	ui.Invoke(func() {
		if !popups[0].closed() {
			t.Error("a fourth popup did not close the oldest")
		}
		for i, want := range map[int]int{1: 0, 2: step, 3: 2 * step} {
			if popups[i].offset != want {
				t.Errorf("popup %d at %d, want %d", i, popups[i].offset, want)
			}
		}
		// Closing one in the middle moves the ones above down.
		popups[2].win.Close()
		if popups[3].offset != step {
			t.Errorf("after closing popup 2, popup 3 at %d, want %d", popups[3].offset, step)
		}
		// A popup coming back to its slot (after Edit…) takes its old place
		// below the newer one.
		popups[2] = showIn(slots[2])
		if popups[2].offset != step || popups[3].offset != 2*step {
			t.Errorf("returning popup at %d and newer at %d, want %d and %d", popups[2].offset, popups[3].offset, step, 2*step)
		}
	})

	restore, hid := HideAll()
	if !hid {
		t.Error("HideAll reported nothing hidden")
	}
	if ui.Call(func() bool { return popups[1].win.IsVisible() }) {
		t.Error("HideAll left a popup visible")
	}
	restore()
	if !ui.Call(func() bool { return popups[1].win.IsVisible() }) {
		t.Error("restore did not show the popup again")
	}
	ui.Invoke(func() {
		for _, p := range popups[1:] {
			p.win.Close()
		}
	})
}
