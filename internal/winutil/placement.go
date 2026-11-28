// Package winutil positions goshot's helper windows (Quick Access popups,
// pins) where Gio itself cannot.
package winutil

import (
	"fmt"
	"image"
)

// Popup layout constants in device pixels at scale 1; callers scale them.
const (
	PopupMargin = 16
	PopupGap    = 12
)

// BottomLeft returns the top-left origin for a popup of size placed in the
// bottom-left corner of workArea. Slot 0 is the lowest popup; each further
// slot stacks one popup height plus gap above the previous. The result is
// clamped so the popup never leaves the work area.
func BottomLeft(workArea image.Rectangle, size image.Point, margin, gap, slot int) image.Point {
	x := workArea.Min.X + margin
	y := workArea.Max.Y - margin - size.Y - slot*(size.Y+gap)
	x = max(workArea.Min.X, min(x, workArea.Max.X-size.X))
	y = max(workArea.Min.Y, min(y, workArea.Max.Y-size.Y))
	return image.Pt(x, y)
}

// ContainingRect returns the first rectangle containing p, or the first
// rectangle if none does (pointer between monitors). ok is false when rects
// is empty.
func ContainingRect(rects []image.Rectangle, p image.Point) (image.Rectangle, bool) {
	if len(rects) == 0 {
		return image.Rectangle{}, false
	}
	for _, r := range rects {
		if p.In(r) {
			return r, true
		}
	}
	return rects[0], true
}

// PopupTitle is the window title of a Quick Access popup. The KWin placement
// script recognises it; slot stacks popups upward from the bottom-left.
func PopupTitle(slot int) string {
	return fmt.Sprintf("goshot quick access %d", slot)
}
