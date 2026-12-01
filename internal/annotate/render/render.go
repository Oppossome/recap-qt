// Package render rasterizes annotation documents. The editor preview and
// every export use it, so what the user sees is exactly what gets saved.
package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"strconv"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"

	"github.com/Oppossome/recap-qt/internal/annotate"
)

// Options controls Render.
type Options struct {
	// ApplyCrop crops the output to the document's crop rectangle.
	ApplyCrop bool
	// Hide lists shape indices not to draw (e.g. text being edited).
	Hide map[int]bool
}

// Render draws st over a copy of base.
func Render(base *image.RGBA, st annotate.State, opts Options) (*image.RGBA, error) {
	out := image.NewRGBA(image.Rect(0, 0, base.Rect.Dx(), base.Rect.Dy()))
	draw.Draw(out, out.Rect, base, base.Rect.Min, draw.Src)
	for i, s := range st.Shapes {
		if opts.Hide[i] {
			continue
		}
		if err := Draw(out, s); err != nil {
			return nil, fmt.Errorf("draw shape %d (%s): %w", i, s.Kind(), err)
		}
	}
	if opts.ApplyCrop && st.Crop != nil {
		r := st.Crop.Image().Intersect(out.Rect)
		if r.Empty() {
			return nil, fmt.Errorf("crop %v lies outside the image", r)
		}
		cropped := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
		draw.Draw(cropped, cropped.Rect, out, r.Min, draw.Src)
		out = cropped
	}
	return out, nil
}

// Draw renders one shape onto dst.
func Draw(dst *image.RGBA, s annotate.Shape) error {
	switch v := s.(type) {
	case annotate.Box:
		drawBox(dst, v)
	case annotate.Segment:
		drawSegment(dst, v)
	case annotate.Stroke:
		mode := blendOver
		if v.K == annotate.KindHighlighter {
			mode = blendMultiply
		}
		fill(dst, polyline(v.Points, v.EffectiveWidth()), v.S.Color, mode)
	case annotate.Text:
		return drawText(dst, v)
	case annotate.Counter:
		return drawCounter(dst, v)
	default:
		return fmt.Errorf("unsupported shape %T", s)
	}
	return nil
}

func drawBox(dst *image.RGBA, b annotate.Box) {
	if b.R.Empty() {
		return
	}
	switch b.K {
	case annotate.KindBlur:
		blur(dst, b.R.Image())
	case annotate.KindPixelate:
		pixelate(dst, b.R.Image())
	case annotate.KindRect, annotate.KindEllipse:
		shape := rectPoly
		if b.K == annotate.KindEllipse {
			shape = ellipsePoly
		}
		if b.S.HasFill() {
			fill(dst, []poly{shape(b.R)}, b.S.Fill, blendOver)
		}
		if b.S.Width <= 0 {
			return
		}
		fill(dst, ringPolys(shape, b.R, b.S.Width), b.S.Color, blendOver)
	}
}

// ringPolys outlines r with a band of width w centred on its edge.
func ringPolys(shape func(annotate.Rect) poly, r annotate.Rect, w float64) []poly {
	half := w / 2
	polys := []poly{shape(r.Inset(-half))}
	if inner := r.Inset(half); !inner.Empty() {
		polys = append(polys, negative(shape(inner)))
	}
	return polys
}

func drawSegment(dst *image.RGBA, s annotate.Segment) {
	if s.K != annotate.KindArrow {
		fill(dst, polyline([]annotate.Point{s.A, s.B}, s.S.Width), s.S.Color, blendOver)
		return
	}
	d := s.B.Sub(s.A)
	length := d.Len()
	if length == 0 {
		return
	}
	headLen, headHalf := annotate.ArrowHead(s.S)
	if headLen > length { // keep short arrows proportional
		scale := length / headLen
		headLen, headHalf = length, headHalf*scale
	}
	dir := d.Mul(1 / length)
	normal := annotate.Pt(-dir.Y, dir.X)
	base := s.B.Sub(dir.Mul(headLen))
	head := positive(poly{s.B, base.Add(normal.Mul(headHalf)), base.Sub(normal.Mul(headHalf))})
	// End the shaft inside the head so the tip stays sharp.
	shaftEnd := s.B.Sub(dir.Mul(headLen * 0.6))
	polys := append(polyline([]annotate.Point{s.A, shaftEnd}, s.S.Width), head)
	fill(dst, polys, s.S.Color, blendOver)
}

// ContrastText picks white or black for drawing on top of bg.
func ContrastText(bg color.NRGBA) color.NRGBA {
	lum := 0.2126*float64(bg.R) + 0.7152*float64(bg.G) + 0.0722*float64(bg.B)
	if lum > 160 {
		return color.NRGBA{A: 255}
	}
	return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
}

func drawText(dst *image.RGBA, t annotate.Text) error {
	if t.Text == "" {
		return nil
	}
	layout, err := annotate.LayoutText(t.Text, t.S.Width)
	if err != nil {
		return err
	}

	if t.S.HasFill() {
		box := annotate.Rect{Min: t.Pos, Max: t.Pos.Add(annotate.Pt(layout.Width+2*layout.Padding, layout.Height()+2*layout.Padding))}
		fill(dst, []poly{roundedRectPoly(box, layout.Padding)}, t.S.Fill, blendOver)
	}
	face, unlock, err := annotate.Face(t.S.Width)
	if err != nil {
		return err
	}
	defer unlock()
	d := font.Drawer{Dst: dst, Src: image.NewUniform(t.S.Color), Face: face}
	for i, line := range layout.Lines {
		x := t.Pos.X + layout.Padding
		y := t.Pos.Y + layout.Padding + layout.Ascent + float64(i)*layout.LineHeight
		d.Dot = fixed.Point26_6{X: toFixed(x), Y: toFixed(y)}
		d.DrawString(line)
	}
	return nil
}

func drawCounter(dst *image.RGBA, c annotate.Counter) error {
	// Without a fill the badge is the foreground colour with a contrasting
	// number; with one, the badge is the fill with a foreground ring and
	// number.
	r := annotate.CounterRadius(c.S)
	badge, number := c.S.Color, ContrastText(c.S.Color)
	if c.S.HasFill() {
		badge, number = c.S.Fill, c.S.Color
	}
	fill(dst, []poly{circlePoly(c.Center, r)}, badge, blendOver)
	if c.S.HasFill() {
		ring := math.Max(2, r*0.12)

		bounds := annotate.Rect{Min: c.Center.Sub(annotate.Pt(r-ring/2, r-ring/2)), Max: c.Center.Add(annotate.Pt(r-ring/2, r-ring/2))}
		fill(dst, ringPolys(ellipsePoly, bounds, ring), c.S.Color, blendOver)
	}

	label := strconv.Itoa(c.N)
	size := r * 1.1
	if len(label) > 1 {
		size = r * 0.9
	}
	face, unlock, err := annotate.Face(math.Round(size))
	if err != nil {
		return err
	}
	defer unlock()
	width := float64(font.MeasureString(face, label)) / 64
	capHeight := float64(face.Metrics().CapHeight) / 64
	d := font.Drawer{Dst: dst, Src: image.NewUniform(number), Face: face}
	d.Dot = fixed.Point26_6{X: toFixed(c.Center.X - width/2), Y: toFixed(c.Center.Y + capHeight/2)}
	d.DrawString(label)
	return nil
}

func toFixed(v float64) fixed.Int26_6 { return fixed.Int26_6(math.Round(v * 64)) }
