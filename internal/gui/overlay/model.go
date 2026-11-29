// Package overlay implements the fullscreen region/window selection UI that is
// drawn over a frozen screenshot.
package overlay

import "image"

// minDragSize is the smallest drag (in image pixels, per axis) treated as an
// area selection; anything smaller counts as a click.
const minDragSize = 4

// Model is the input-independent selection state. All coordinates are image
// pixels relative to the frozen screenshot.
type Model struct {
	bounds  image.Rectangle
	windows []image.Rectangle // topmost first, clipped to bounds

	cursor     image.Point
	haveCursor bool
	dragging   bool
	anchor     image.Point
	done       bool
	result     image.Rectangle
}

// NewModel creates a model for an image with the given bounds and snappable
// window rectangles (topmost first). Windows outside bounds are dropped.
func NewModel(bounds image.Rectangle, windows []image.Rectangle) *Model {
	m := &Model{bounds: bounds}
	for _, w := range windows {
		if c := w.Intersect(bounds); !c.Empty() {
			m.windows = append(m.windows, c)
		}
	}
	return m
}

// Move records the pointer position without a button pressed.
func (m *Model) Move(p image.Point) {
	m.cursor, m.haveCursor = m.clamp(p), true
}

// Press starts a potential drag.
func (m *Model) Press(p image.Point) {
	m.Move(p)
	m.dragging = true
	m.anchor = m.cursor
}

// Drag updates the pointer while the button is held.
func (m *Model) Drag(p image.Point) {
	m.Move(p)
}

// Release ends the drag. A real drag selects the dragged area; a click
// selects the window under the pointer, if any. It reports whether a
// selection was made.
func (m *Model) Release(p image.Point) bool {
	m.Move(p)
	if !m.dragging {
		return false
	}
	m.dragging = false
	if r := m.dragRect(); r.Dx() >= minDragSize && r.Dy() >= minDragSize {
		return m.finish(r)
	}
	if w, ok := m.windowAt(m.cursor); ok {
		return m.finish(w)
	}
	return false
}

// Confirm selects the hovered window, or the whole image if no window is
// under the pointer (keyboard "Enter").
func (m *Model) Confirm() bool {
	if w, ok := m.windowAt(m.cursor); ok && m.haveCursor {
		return m.finish(w)
	}
	return m.finish(m.bounds)
}

func (m *Model) finish(r image.Rectangle) bool {
	m.done, m.result = true, r
	return true
}

// Done reports whether a selection has been made, and returns it.
func (m *Model) Done() (image.Rectangle, bool) { return m.result, m.done }

// Cursor returns the last pointer position and whether one is known.
func (m *Model) Cursor() (image.Point, bool) { return m.cursor, m.haveCursor }

// Highlight is the rectangle to draw as the current candidate: the drag area
// while dragging past the click threshold, otherwise the hovered window.
// ok is false when nothing should be highlighted.
func (m *Model) Highlight() (r image.Rectangle, isDrag, ok bool) {
	if m.dragging {
		if r := m.dragRect(); r.Dx() >= minDragSize || r.Dy() >= minDragSize {
			return r, true, true
		}
	}
	if !m.haveCursor {
		return image.Rectangle{}, false, false
	}
	w, ok := m.windowAt(m.cursor)
	return w, false, ok
}

// dragRect is the inclusive rectangle between anchor and cursor: dragging
// from pixel (0,0) to pixel (9,9) selects 10x10 pixels.
func (m *Model) dragRect() image.Rectangle {
	r := image.Rectangle{Min: m.anchor, Max: m.cursor}.Canon()
	r.Max = r.Max.Add(image.Pt(1, 1))
	return r.Intersect(m.bounds)
}

func (m *Model) windowAt(p image.Point) (image.Rectangle, bool) {
	for _, w := range m.windows {
		if p.In(w) {
			return w, true
		}
	}
	return image.Rectangle{}, false
}

func (m *Model) clamp(p image.Point) image.Point {
	if m.bounds.Empty() {
		return p
	}
	p.X = max(m.bounds.Min.X, min(p.X, m.bounds.Max.X-1))
	p.Y = max(m.bounds.Min.Y, min(p.Y, m.bounds.Max.Y-1))
	return p
}
