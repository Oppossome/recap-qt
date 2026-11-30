// Package placement positions goshot's helper windows (Quick Access popups,
// pins) where the GUI toolkit itself cannot.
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
	// PopupMargin is the gap between Quick Access popups and the work area
	// edges; PopupGap separates stacked popups.
	PopupMargin = 16
	PopupGap    = 12
)

// bottomLeft returns the top-left origin for a popup of size placed in the
// bottom-left corner of workArea, raised by below pixels for the popups
// stacked under it. The result is
// clamped so the popup never leaves the work area.
func bottomLeft(workArea image.Rectangle, size image.Point, margin, below int) image.Point {
	x := workArea.Min.X + margin
	y := workArea.Max.Y - margin - size.Y - below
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

// PopupPosition places a Quick Access popup at the bottom-left, above
// below logical pixels of stacked popups (their heights and gaps).
func PopupPosition(below int, scale float32) Position {
	return func(work image.Rectangle, size image.Point) image.Point {
		return bottomLeft(work, size, int(PopupMargin*scale), int(float32(below)*scale))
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

// RecordingPart is one of the recording windows placed around the recorded
// area: the bar, or one edge of the frame.
type RecordingPart string

// RecordingBar is the recording bar when it sits beside the recorded area.
const RecordingBar RecordingPart = "bar"

// RecordingFrame is edge side (0–3) of the frame around the recorded area.
func RecordingFrame(side int) RecordingPart {
	return RecordingPart(fmt.Sprintf("frame %d", side))
}

// RecordingPartTitle is the window title of a recording window at origin
// (compositor coordinates): "goshot recording <part> at <x>,<y>". The KWin
// script moves the window there.
func RecordingPartTitle(part RecordingPart, origin image.Point) string {
	return fmt.Sprintf("%s %s at %d,%d", RecordingTitle, part, origin.X, origin.Y)
}

// recordingPartPattern matches RecordingPartTitle; kwin/placement.js uses
// the same one.
var recordingPartPattern = regexp.MustCompile(`^goshot recording (bar|frame [0-3]) at (-?\d+),(-?\d+)$`)

// ParseRecordingPartTitle reverses RecordingPartTitle. ok is false for
// other titles.
func ParseRecordingPartTitle(title string) (part RecordingPart, origin image.Point, ok bool) {
	m := recordingPartPattern.FindStringSubmatch(title)
	if m == nil {
		return "", image.Point{}, false
	}
	num := func(s string) int { v, _ := strconv.Atoi(s); return v } //nolint:errcheck // digits matched above
	return RecordingPart(m[1]), image.Pt(num(m[2]), num(m[3])), true
}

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

// HandleKind is the windowing system a Handle belongs to.
type HandleKind int

// Handle kinds.
const (
	// HandleUnknown is a window whose native handle is not available.
	HandleUnknown HandleKind = iota
	// HandleX11 is an X11 window; Handle.XID is set.
	HandleX11
	// HandleWayland is a Wayland surface; it has no global handle.
	HandleWayland
	// HandleWin32 is a Win32 window; Handle.HWND is set.
	HandleWin32
)

// Handle identifies a native window independently of the GUI toolkit.
type Handle struct {
	Kind HandleKind
	XID  uint32
	HWND uintptr
}

// X11Handle returns the handle of the X11 window xid.
func X11Handle(xid uint32) Handle { return Handle{Kind: HandleX11, XID: xid} }

// Win32Handle returns the handle of the Win32 window hwnd.
func Win32Handle(hwnd uintptr) Handle { return Handle{Kind: HandleWin32, HWND: hwnd} }

// WaylandHandle returns the handle of a Wayland surface.
func WaylandHandle() Handle { return Handle{Kind: HandleWayland} }

func (k HandleKind) String() string {
	switch k {
	case HandleX11:
		return "X11"
	case HandleWayland:
		return "Wayland"
	case HandleWin32:
		return "Win32"
	default:
		return "unknown"
	}
}
