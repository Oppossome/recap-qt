package overlay

import "image"

// Selection handle indices, clockwise from the top-left corner.
const (
	handleTopLeft = iota
	handleTop
	handleTopRight
	handleRight
	handleBottomRight
	handleBottom
	handleBottomLeft
	handleLeft
	handleCount
)

// minSelection is the smallest selection side, in image pixels.
const minSelection = 4

// SelectionHandles returns the resize handles of r: corners and edge
// midpoints, indexed by the handle constants.
func SelectionHandles(r image.Rectangle) [handleCount]image.Point {
	mx, my := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
	return [handleCount]image.Point{
		r.Min,
		{mx, r.Min.Y},
		{r.Max.X, r.Min.Y},
		{r.Max.X, my},
		r.Max,
		{mx, r.Max.Y},
		{r.Min.X, r.Max.Y},
		{r.Min.X, my},
	}
}

// HandleAt returns the handle of r within tol of p, or -1.
func HandleAt(r image.Rectangle, p image.Point, tol int) int {
	for i, h := range SelectionHandles(r) {
		d := p.Sub(h)
		if d.X*d.X+d.Y*d.Y <= tol*tol {
			return i
		}
	}
	return -1
}

// ResizeSelection moves handle h of r to p. The opposite corner or edge
// stays fixed; dragging past it flips the selection. The result is clamped
// to bounds and never smaller than minSelection.
func ResizeSelection(r image.Rectangle, h int, p image.Point, bounds image.Rectangle) image.Rectangle {
	x0, y0, x1, y1 := r.Min.X, r.Min.Y, r.Max.X, r.Max.Y
	switch h {
	case handleTopLeft:
		x0, y0 = p.X, p.Y
	case handleTop:
		y0 = p.Y
	case handleTopRight:
		x1, y0 = p.X, p.Y
	case handleRight:
		x1 = p.X
	case handleBottomRight:
		x1, y1 = p.X, p.Y
	case handleBottom:
		y1 = p.Y
	case handleBottomLeft:
		x0, y1 = p.X, p.Y
	case handleLeft:
		x0 = p.X
	default:
		return r
	}
	out := image.Rect(x0, y0, x1, y1).Intersect(bounds) // Rect canonicalises
	if out.Dx() < minSelection {
		out.Max.X = min(out.Min.X+minSelection, bounds.Max.X)
		out.Min.X = out.Max.X - minSelection
	}
	if out.Dy() < minSelection {
		out.Max.Y = min(out.Min.Y+minSelection, bounds.Max.Y)
		out.Min.Y = out.Max.Y - minSelection
	}
	return out
}

// MoveSelection shifts r by d, keeping its size, and clamps it to bounds.
func MoveSelection(r image.Rectangle, d image.Point, bounds image.Rectangle) image.Rectangle {
	out := r.Add(d)
	if out.Min.X < bounds.Min.X {
		out = out.Add(image.Pt(bounds.Min.X-out.Min.X, 0))
	}
	if out.Max.X > bounds.Max.X {
		out = out.Sub(image.Pt(out.Max.X-bounds.Max.X, 0))
	}
	if out.Min.Y < bounds.Min.Y {
		out = out.Add(image.Pt(0, bounds.Min.Y-out.Min.Y))
	}
	if out.Max.Y > bounds.Max.Y {
		out = out.Sub(image.Pt(0, out.Max.Y-bounds.Max.Y))
	}
	return out.Intersect(bounds) // only shrinks if r is larger than bounds
}
