package ui

import (
	"fmt"
	"image"
	"image/color"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/glib/v2"
)

// Surface copies img into a new cairo ARGB32 image surface. image.RGBA is
// already alpha-premultiplied, so only the byte order changes.
func Surface(img *image.RGBA) *cairo.Surface {
	b := img.Bounds()
	s := cairo.CreateImageSurface(cairo.FormatARGB32, b.Dx(), b.Dy())
	s.Flush()
	rgbaToBGRA(s.Data(), s.Stride(), img)
	s.MarkDirty()
	return s
}

// rgbaToBGRA writes img into dst, a native-endian ARGB32 buffer (B, G, R, A
// in memory on little-endian machines) with the given row stride.
func rgbaToBGRA(dst []byte, stride int, img *image.RGBA) {
	b := img.Bounds()
	for y := range b.Dy() {
		src := img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):]
		row := dst[y*stride:]
		for x := range b.Dx() {
			i := x * 4
			row[i+0] = src[i+2]
			row[i+1] = src[i+1]
			row[i+2] = src[i+0]
			row[i+3] = src[i+3]
		}
	}
}

// SurfacePattern returns a pattern for s that samples with filter, for
// example cairo.FilterNearest for a pixel-exact magnifier.
func SurfacePattern(s *cairo.Surface, filter cairo.Filter) *cairo.Pattern {
	p, err := cairo.NewPatternForSurface(s)
	if err != nil {
		// Only fails when cairo is out of memory.
		panic(err)
	}
	p.PatternSetFilter(filter)
	return p
}

// Texture copies img into a GDK texture for gtk.Picture, gtk.Image and
// snapshots.
func Texture(img *image.RGBA) *gdk.MemoryTexture {
	b := img.Bounds()
	stride := b.Dx() * 4
	pix := img.Pix
	if img.Stride != stride || b.Min != (image.Point{}) {
		pix = make([]byte, stride*b.Dy())
		for y := range b.Dy() {
			copy(pix[y*stride:(y+1)*stride], img.Pix[img.PixOffset(b.Min.X, b.Min.Y+y):])
		}
	}
	return gdk.NewMemoryTexture(b.Dx(), b.Dy(), gdk.MemoryR8G8B8A8Premultiplied, glib.NewBytes(pix), uint(stride))
}

// LinearGradient returns a pattern blending from at (x0, y0) to to at
// (x1, y1).
func LinearGradient(x0, y0, x1, y1 float64, from, to color.NRGBA) (*cairo.Pattern, error) {
	p, err := cairo.NewPatternLinear(x0, y0, x1, y1)
	if err != nil {
		return nil, fmt.Errorf("create gradient: %w", err)
	}
	for i, c := range []color.NRGBA{from, to} {
		if err := p.AddColorStopRGBA(float64(i), float64(c.R)/255, float64(c.G)/255, float64(c.B)/255, float64(c.A)/255); err != nil {
			return nil, fmt.Errorf("gradient stop: %w", err)
		}
	}
	return p, nil
}

// PaintSurfaceIn draws s stretched over r, clipped to rounded corners,
// sampling with filter.
func PaintSurfaceIn(cr *cairo.Context, s *cairo.Surface, r image.Rectangle, radius float64, filter cairo.Filter) {
	ClipRRect(cr, r, radius)
	cr.Translate(float64(r.Min.X), float64(r.Min.Y))
	cr.Scale(float64(r.Dx())/float64(s.Width()), float64(r.Dy())/float64(s.Height()))
	cr.SetSource(SurfacePattern(s, filter))
	cr.Paint()
	cr.Restore()
}
