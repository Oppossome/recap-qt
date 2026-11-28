// Package annotate is the non-destructive annotation document model: shapes
// drawn over a base image, crop, and undo/redo history. It has no UI or
// rendering dependencies.
package annotate

import (
	"image"
	"math"
)

// Point is a position in image pixels.
type Point struct{ X, Y float64 }

// Pt is shorthand for Point{x, y}.
func Pt(x, y float64) Point { return Point{x, y} }

// Add returns p+q.
func (p Point) Add(q Point) Point { return Point{p.X + q.X, p.Y + q.Y} }

// Sub returns p-q.
func (p Point) Sub(q Point) Point { return Point{p.X - q.X, p.Y - q.Y} }

// Mul returns p scaled by s.
func (p Point) Mul(s float64) Point { return Point{p.X * s, p.Y * s} }

// Len returns the distance from the origin.
func (p Point) Len() float64 { return math.Hypot(p.X, p.Y) }

// Rect is an axis-aligned rectangle in image pixels.
type Rect struct{ Min, Max Point }

// RectFromPoints returns the canonical rectangle spanning a and b.
func RectFromPoints(a, b Point) Rect {
	return Rect{
		Min: Point{math.Min(a.X, b.X), math.Min(a.Y, b.Y)},
		Max: Point{math.Max(a.X, b.X), math.Max(a.Y, b.Y)},
	}
}

// Dx is the width.
func (r Rect) Dx() float64 { return r.Max.X - r.Min.X }

// Dy is the height.
func (r Rect) Dy() float64 { return r.Max.Y - r.Min.Y }

// Empty reports whether r has no area.
func (r Rect) Empty() bool { return r.Dx() <= 0 || r.Dy() <= 0 }

// Contains reports whether p lies inside r (edges inclusive).
func (r Rect) Contains(p Point) bool {
	return p.X >= r.Min.X && p.X <= r.Max.X && p.Y >= r.Min.Y && p.Y <= r.Max.Y
}

// Inset shrinks r by d on every side (negative d grows it).
func (r Rect) Inset(d float64) Rect {
	return Rect{Min: r.Min.Add(Point{d, d}), Max: r.Max.Sub(Point{d, d})}
}

// Translate moves r by d.
func (r Rect) Translate(d Point) Rect { return Rect{Min: r.Min.Add(d), Max: r.Max.Add(d)} }

// Union returns the smallest rectangle containing r and s.
func (r Rect) Union(s Rect) Rect {
	return Rect{
		Min: Point{math.Min(r.Min.X, s.Min.X), math.Min(r.Min.Y, s.Min.Y)},
		Max: Point{math.Max(r.Max.X, s.Max.X), math.Max(r.Max.Y, s.Max.Y)},
	}
}

// Center returns the midpoint.
func (r Rect) Center() Point { return Point{(r.Min.X + r.Max.X) / 2, (r.Min.Y + r.Max.Y) / 2} }

// Image returns the integer pixel rectangle covering r.
func (r Rect) Image() image.Rectangle {
	return image.Rect(int(math.Floor(r.Min.X)), int(math.Floor(r.Min.Y)), int(math.Ceil(r.Max.X)), int(math.Ceil(r.Max.Y)))
}

// RectFromImage converts an integer rectangle.
func RectFromImage(r image.Rectangle) Rect {
	return Rect{Min: Point{float64(r.Min.X), float64(r.Min.Y)}, Max: Point{float64(r.Max.X), float64(r.Max.Y)}}
}

// distToSegment returns the distance from p to segment ab.
func distToSegment(p, a, b Point) float64 {
	ab := b.Sub(a)
	l2 := ab.X*ab.X + ab.Y*ab.Y
	if l2 == 0 {
		return p.Sub(a).Len()
	}
	t := ((p.X-a.X)*ab.X + (p.Y-a.Y)*ab.Y) / l2
	t = math.Max(0, math.Min(1, t))
	return p.Sub(a.Add(ab.Mul(t))).Len()
}

// boundsOf returns the bounding rectangle of pts.
func boundsOf(pts []Point) Rect {
	if len(pts) == 0 {
		return Rect{}
	}
	r := Rect{Min: pts[0], Max: pts[0]}
	for _, p := range pts[1:] {
		r = r.Union(Rect{Min: p, Max: p})
	}
	return r
}

// SnapSquare adjusts b so that the rectangle from a to b is a square, keeping
// the drag direction (shift-drag for rectangles and ellipses).
func SnapSquare(a, b Point) Point {
	d := b.Sub(a)
	side := math.Max(math.Abs(d.X), math.Abs(d.Y))
	return Point{a.X + math.Copysign(side, d.X), a.Y + math.Copysign(side, d.Y)}
}

// SnapAngle adjusts b so that segment ab lies on a multiple of 45 degrees
// (shift-drag for lines and arrows).
func SnapAngle(a, b Point) Point {
	d := b.Sub(a)
	length := d.Len()
	if length == 0 {
		return b
	}
	step := math.Pi / 4
	angle := math.Round(math.Atan2(d.Y, d.X)/step) * step
	return Point{a.X + length*math.Cos(angle), a.Y + length*math.Sin(angle)}
}
