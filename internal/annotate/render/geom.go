package render

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"

	"golang.org/x/image/vector"

	"github.com/Oppossome/recap-qt/internal/annotate"
)

// poly is a closed polygon in image pixels.
type poly []annotate.Point

// signedArea is positive for one winding direction and negative for the other.
func signedArea(p poly) float64 {
	a := 0.0
	for i := range p {
		j := (i + 1) % len(p)
		a += p[i].X*p[j].Y - p[j].X*p[i].Y
	}
	return a / 2
}

// The vector rasterizer takes the absolute value of accumulated coverage,
// so overlapping polygons with opposite windings cancel out. Every solid
// polygon is therefore normalised to positive winding, and holes are
// emitted with negative winding.

func positive(p poly) poly {
	if signedArea(p) < 0 {
		return reversed(p)
	}
	return p
}

func negative(p poly) poly {
	if signedArea(p) > 0 {
		return reversed(p)
	}
	return p
}

func reversed(p poly) poly {
	out := slices.Clone(p)
	slices.Reverse(out)
	return out
}

func rectPoly(r annotate.Rect) poly {
	return positive(poly{r.Min, {X: r.Max.X, Y: r.Min.Y}, r.Max, {X: r.Min.X, Y: r.Max.Y}})
}

// ellipsePoly approximates the ellipse inscribed in r.
func ellipsePoly(r annotate.Rect) poly {
	c := r.Center()
	rx, ry := r.Dx()/2, r.Dy()/2
	n := int(math.Max(24, math.Min(360, (rx+ry)*math.Pi/3)))
	p := make(poly, n)
	for i := range n {
		a := 2 * math.Pi * float64(i) / float64(n)
		p[i] = annotate.Pt(c.X+rx*math.Cos(a), c.Y+ry*math.Sin(a))
	}
	return positive(p)
}

func circlePoly(c annotate.Point, r float64) poly {
	return ellipsePoly(annotate.Rect{Min: c.Sub(annotate.Pt(r, r)), Max: c.Add(annotate.Pt(r, r))})
}

// segmentQuad is the rectangle covering segment ab with width w (butt ends).
func segmentQuad(a, b annotate.Point, w float64) poly {
	d := b.Sub(a)
	l := d.Len()
	if l == 0 {
		return nil
	}
	n := annotate.Pt(-d.Y/l*w/2, d.X/l*w/2)
	return positive(poly{a.Add(n), b.Add(n), b.Sub(n), a.Sub(n)})
}

// polyline returns polygons for a round-capped, round-joined line.
func polyline(pts []annotate.Point, w float64) []poly {
	var out []poly
	for i, p := range pts {
		out = append(out, circlePoly(p, w/2))
		if i > 0 {
			if q := segmentQuad(pts[i-1], p, w); q != nil {
				out = append(out, q)
			}
		}
	}
	return out
}

// roundedRectPoly approximates a rectangle with rounded corners.
func roundedRectPoly(r annotate.Rect, radius float64) poly {
	radius = math.Min(radius, math.Min(r.Dx(), r.Dy())/2)
	if radius <= 0 {
		return rectPoly(r)
	}
	const steps = 8
	corners := []struct {
		c     annotate.Point
		start float64
	}{
		{annotate.Pt(r.Max.X-radius, r.Min.Y+radius), -math.Pi / 2},
		{annotate.Pt(r.Max.X-radius, r.Max.Y-radius), 0},
		{annotate.Pt(r.Min.X+radius, r.Max.Y-radius), math.Pi / 2},
		{annotate.Pt(r.Min.X+radius, r.Min.Y+radius), math.Pi},
	}
	var p poly
	for _, k := range corners {
		for i := 0; i <= steps; i++ {
			a := k.start + math.Pi/2*float64(i)/steps
			p = append(p, annotate.Pt(k.c.X+radius*math.Cos(a), k.c.Y+radius*math.Sin(a)))
		}
	}
	return positive(p)
}

// blendMode selects how a coverage mask is composited.
type blendMode int

const (
	blendOver blendMode = iota
	blendMultiply
)

// fill rasterizes polys (antialiased) and composites colour c onto dst.
func fill(dst *image.RGBA, polys []poly, c color.NRGBA, mode blendMode) {
	var bounds annotate.Rect
	first := true
	for _, p := range polys {
		for _, pt := range p {
			r := annotate.Rect{Min: pt, Max: pt}
			if first {
				bounds, first = r, false
			} else {
				bounds = bounds.Union(r)
			}
		}
	}
	if first {
		return
	}
	area := bounds.Image().Intersect(dst.Rect)
	if area.Empty() {
		return
	}

	ras := vector.NewRasterizer(area.Dx(), area.Dy())
	ox, oy := float32(area.Min.X), float32(area.Min.Y)
	for _, p := range polys {
		if len(p) < 3 {
			continue
		}
		ras.MoveTo(float32(p[0].X)-ox, float32(p[0].Y)-oy)
		for _, pt := range p[1:] {
			ras.LineTo(float32(pt.X)-ox, float32(pt.Y)-oy)
		}
		ras.ClosePath()
	}
	mask := image.NewAlpha(image.Rect(0, 0, area.Dx(), area.Dy()))
	ras.Draw(mask, mask.Rect, image.Opaque, image.Point{})

	switch mode {
	case blendMultiply:
		multiply(dst, area, mask, c)
	default:
		draw.DrawMask(dst, area, image.NewUniform(c), image.Point{}, mask, image.Point{}, draw.Over)
	}
}

// multiply darkens dst by c where the mask covers it, like a highlighter
// pen: white becomes c, dark text stays dark. c's alpha scales the effect.
func multiply(dst *image.RGBA, area image.Rectangle, mask *image.Alpha, c color.NRGBA) {
	strength := uint32(c.A)
	for y := area.Min.Y; y < area.Max.Y; y++ {
		row := dst.Pix[dst.PixOffset(area.Min.X, y):]
		mrow := mask.Pix[(y-area.Min.Y)*mask.Stride:]
		for x := 0; x < area.Dx(); x++ {
			cov := uint32(mrow[x]) * strength / 255
			if cov == 0 {
				continue
			}
			px := row[x*4 : x*4+4]
			for ch, cc := range [3]uint32{uint32(c.R), uint32(c.G), uint32(c.B)} {
				d := uint32(px[ch])
				m := d * cc / 255
				px[ch] = uint8((d*(255-cov) + m*cov) / 255)
			}
		}
	}
}
