// Package placement positions goshot's helper windows (Quick Access popups,
// pins) where Gio itself cannot.
package placement

import (
	"errors"
	"fmt"
	"image"
	"regexp"
	"strconv"
)

// Popup layout constants in device pixels at scale 1; callers scale them.
const (
	popupMargin = 16
	popupGap    = 12
)

// bottomLeft returns the top-left origin for a popup of size placed in the
// bottom-left corner of workArea. Slot 0 is the lowest popup; each further
// slot stacks one popup height plus gap above the previous. The result is
// clamped so the popup never leaves the work area.
func bottomLeft(workArea image.Rectangle, size image.Point, margin, gap, slot int) image.Point {
	x := workArea.Min.X + margin
	y := workArea.Max.Y - margin - size.Y - slot*(size.Y+gap)
	x = max(workArea.Min.X, min(x, workArea.Max.X-size.X))
	y = max(workArea.Min.Y, min(y, workArea.Max.Y-size.Y))
	return image.Pt(x, y)
}

// containingRect returns the first rectangle containing p, or the first
// rectangle if none does (pointer between monitors). ok is false when rects
// is empty.
func containingRect(rects []image.Rectangle, p image.Point) (image.Rectangle, bool) {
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

// Position computes a window's top-left corner from the work area of the
// active monitor and the window size (all in device pixels).
type Position func(work image.Rectangle, size image.Point) image.Point

// PopupPosition places Quick Access popup number slot at the bottom-left.
func PopupPosition(slot int, scale float32) Position {
	return func(work image.Rectangle, size image.Point) image.Point {
		return bottomLeft(work, size, int(popupMargin*scale), int(popupGap*scale), slot)
	}
}

// TopCenter places a window centred at the top of the work area with a
// margin, clamped inside it (used for the recording bar).
func TopCenter(margin int) Position {
	return func(work image.Rectangle, size image.Point) image.Point {
		x := work.Min.X + (work.Dx()-size.X)/2
		y := work.Min.Y + margin
		x = max(work.Min.X, min(x, work.Max.X-size.X))
		y = max(work.Min.Y, min(y, work.Max.Y-size.Y))
		return image.Pt(x, y)
	}
}

// RecordingTitle is the recording bar's window title; the KWin placement
// script recognises it.
const RecordingTitle = "goshot recording"

// ErrUnsupported means this desktop offers no way to do what was asked
// (e.g. window opacity on Wayland compositors other than KWin).
var ErrUnsupported = errors.New("not supported on this desktop")

// pinPrefix starts every pin window title; the KWin script matches it.
const pinPrefix = "goshot pin "

// Pin describes a pin window to the KWin script through its title, the
// only channel a Wayland client has to it.
type Pin struct {
	// Slot numbers pins so their titles are unique.
	Slot int
	// HasOrigin is set when the pin goes over the pixels it was captured
	// from; otherwise the desktop places it.
	HasOrigin bool
	// Origin is where the pin's top-left corner goes, in compositor
	// (logical) coordinates.
	Origin image.Point
	// Opacity is 10–100 percent.
	Opacity int
}

// PinTitle is the window title of a pin, following the PopupTitle
// convention: "goshot pin <slot> [at <x>,<y>] opacity <percent>".
func PinTitle(p Pin) string {
	at := ""
	if p.HasOrigin {
		at = fmt.Sprintf(" at %d,%d", p.Origin.X, p.Origin.Y)
	}
	return fmt.Sprintf("%s%d%s opacity %d", pinPrefix, p.Slot, at, p.Opacity)
}

// pinTitlePattern matches PinTitle; kwin/placement.js uses the same one.
var pinTitlePattern = regexp.MustCompile(`^goshot pin (\d+)(?: at (-?\d+),(-?\d+))? opacity (\d+)$`)

// ParsePinTitle reverses PinTitle. ok is false for other titles.
func ParsePinTitle(title string) (p Pin, ok bool) {
	m := pinTitlePattern.FindStringSubmatch(title)
	if m == nil {
		return Pin{}, false
	}
	num := func(s string) int { v, _ := strconv.Atoi(s); return v } //nolint:errcheck // digits matched above
	p = Pin{Slot: num(m[1]), Opacity: num(m[4])}
	if m[2] != "" {
		p.HasOrigin, p.Origin = true, image.Pt(num(m[2]), num(m[3]))
	}
	return p, true
}

// At returns a Position that puts a window's top-left corner at p,
// ignoring the work area.
func At(p image.Point) Position {
	return func(image.Rectangle, image.Point) image.Point { return p }
}

// Center returns a Position that centres a window in the work area.
func Center() Position {
	return func(work image.Rectangle, size image.Point) image.Point {
		x := work.Min.X + (work.Dx()-size.X)/2
		y := work.Min.Y + (work.Dy()-size.Y)/2
		return image.Pt(max(work.Min.X, x), max(work.Min.Y, y))
	}
}
