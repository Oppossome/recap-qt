package beautify

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"os"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/vector"
)

// Apply renders img on the style's background.
func Apply(img image.Image, s Style) (*image.RGBA, error) {
	if err := s.Validate(); err != nil {
		return nil, fmt.Errorf("beautify: %w", err)
	}
	b := img.Bounds()
	if b.Empty() {
		return nil, fmt.Errorf("beautify: empty image")
	}
	if err := s.checkRadius(b.Size()); err != nil {
		return nil, fmt.Errorf("beautify: %w", err)
	}
	canvasSize, at := Layout(b.Size(), s.Padding, s.Aspect)
	canvas := image.NewRGBA(image.Rectangle{Max: canvasSize})
	if err := paintBackground(canvas, s.Background); err != nil {
		return nil, err
	}
	shot := image.Rectangle{Min: at, Max: at.Add(b.Size())}
	mask := roundedMask(b.Size(), s.CornerRadius)
	if !s.Shadow.IsZero() {
		drawShadow(canvas, mask, shot.Min, s.Shadow)
	}
	draw.DrawMask(canvas, shot, img, b.Min, mask, image.Point{}, draw.Over)
	return canvas, nil
}

// Layout returns the canvas size for a screenshot of size with padding on
// each side, grown to the aspect ratio, and where the screenshot's top-left
// corner goes (centred).
func Layout(size image.Point, padding int, aspect Aspect) (canvas, at image.Point) {
	canvas = size.Add(image.Pt(2*padding, 2*padding))
	if r := aspect.ratio(); r > 0 {
		if float64(canvas.X)/float64(canvas.Y) < r {
			canvas.X = int(math.Ceil(float64(canvas.Y) * r))
		} else {
			canvas.Y = int(math.Ceil(float64(canvas.X) / r))
		}
	}
	at = image.Pt((canvas.X-size.X)/2, (canvas.Y-size.Y)/2)
	return canvas, at
}

// Scaled returns the style with its pixel sizes multiplied by f, for
// rendering a downscaled preview that looks like the full-size result.
func (s Style) Scaled(f float64) Style {
	sc := func(v int) int { return int(math.Round(float64(v) * f)) }
	s.Padding = sc(s.Padding)
	s.CornerRadius = sc(s.CornerRadius)
	s.Shadow.Blur = sc(s.Shadow.Blur)
	s.Shadow.OffsetY = sc(s.Shadow.OffsetY)
	return s
}

func paintBackground(dst *image.RGBA, bg Background) error {
	switch bg := bg.(type) {
	case Solid:
		draw.Draw(dst, dst.Rect, image.NewUniform(bg.Color), image.Point{}, draw.Src)
	case Gradient:
		paintGradient(dst, bg)
	case Image:
		src, err := loadImage(bg.Path)
		if err != nil {
			return err
		}
		coverScale(dst, src)
	default:
		return fmt.Errorf("beautify: unknown background %T", bg)
	}
	return nil
}

func loadImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open background image: %w", err)
	}
	defer func() { _ = f.Close() }()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode background image %s: %w", path, err)
	}
	return img, nil
}

// coverScale scales src to cover dst completely, centred and cropped.
func coverScale(dst *image.RGBA, src image.Image) {
	sb := src.Bounds()
	scale := math.Max(float64(dst.Rect.Dx())/float64(sb.Dx()), float64(dst.Rect.Dy())/float64(sb.Dy()))
	// The part of src that, scaled, exactly covers dst.
	w := int(math.Round(float64(dst.Rect.Dx()) / scale))
	h := int(math.Round(float64(dst.Rect.Dy()) / scale))
	x := sb.Min.X + (sb.Dx()-w)/2
	y := sb.Min.Y + (sb.Dy()-h)/2
	xdraw.ApproxBiLinear.Scale(dst, dst.Rect, src, image.Rect(x, y, x+w, y+h), xdraw.Src, nil)
}

// gradientSteps is the resolution of the gradient lookup table.
const gradientSteps = 1024

// paintGradient fills dst with a linear gradient interpolated in linear
// light, so the midpoint of two saturated colours is not muddy.
func paintGradient(dst *image.RGBA, g Gradient) {
	lut := gradientLUT(g.From, g.To)
	w, h := float64(dst.Rect.Dx()), float64(dst.Rect.Dy())
	rad := g.AngleDeg * math.Pi / 180
	dx, dy := math.Sin(rad), -math.Cos(rad)
	// CSS gradient line length: the corners get exactly t=0 and t=1.
	length := math.Abs(w*dx) + math.Abs(h*dy)
	cx, cy := w/2, h/2
	for y := range dst.Rect.Dy() {
		row := dst.Pix[y*dst.Stride:]
		py := float64(y) + 0.5 - cy
		for x := range dst.Rect.Dx() {
			px := float64(x) + 0.5 - cx
			t := (px*dx+py*dy)/length + 0.5
			i := int(math.Round(math.Max(0, math.Min(1, t)) * (gradientSteps - 1)))
			c := lut[i]
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = c.R, c.G, c.B, 0xff
		}
	}
}

func gradientLUT(from, to color.NRGBA) []color.NRGBA {
	lut := make([]color.NRGBA, gradientSteps)
	f := [3]float64{toLinear(from.R), toLinear(from.G), toLinear(from.B)}
	t := [3]float64{toLinear(to.R), toLinear(to.G), toLinear(to.B)}
	for i := range lut {
		k := float64(i) / (gradientSteps - 1)
		mix := func(c int) uint8 { return fromLinear(f[c] + (t[c]-f[c])*k) }
		lut[i] = color.NRGBA{R: mix(0), G: mix(1), B: mix(2), A: 0xff}
	}
	return lut
}

func toLinear(v uint8) float64 {
	c := float64(v) / 255
	if c <= 0.04045 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func fromLinear(c float64) uint8 {
	if c <= 0.0031308 {
		c *= 12.92
	} else {
		c = 1.055*math.Pow(c, 1/2.4) - 0.055
	}
	return uint8(math.Round(math.Max(0, math.Min(1, c)) * 255))
}

// roundedMask rasterises a rounded rectangle of size with corner radius r.
func roundedMask(size image.Point, r int) *image.Alpha {
	mask := image.NewAlpha(image.Rectangle{Max: size})
	if r <= 0 {
		draw.Draw(mask, mask.Rect, image.Opaque, image.Point{}, draw.Src)
		return mask
	}
	w, h, rr := float32(size.X), float32(size.Y), float32(r)
	// Cubic Bézier circle approximation.
	const k = 0.5522847498
	z := vector.NewRasterizer(size.X, size.Y)
	z.MoveTo(rr, 0)
	z.LineTo(w-rr, 0)
	z.CubeTo(w-rr+k*rr, 0, w, rr-k*rr, w, rr)
	z.LineTo(w, h-rr)
	z.CubeTo(w, h-rr+k*rr, w-rr+k*rr, h, w-rr, h)
	z.LineTo(rr, h)
	z.CubeTo(rr-k*rr, h, 0, h-rr+k*rr, 0, h-rr)
	z.LineTo(0, rr)
	z.CubeTo(0, rr-k*rr, rr-k*rr, 0, rr, 0)
	z.ClosePath()
	z.Draw(mask, mask.Rect, image.Opaque, image.Point{})
	return mask
}

// drawShadow composites a blurred, offset copy of mask (placed at at) in
// black over dst.
func drawShadow(dst *image.RGBA, mask *image.Alpha, at image.Point, s Shadow) {
	radius := (s.Blur + 2) / 3 // three box passes spread about 3× the radius
	spread := 3 * radius
	place := mask.Rect.Add(at).Add(image.Pt(0, s.OffsetY))
	area := place.Inset(-spread).Intersect(dst.Rect)
	if area.Empty() {
		return
	}
	shadow := image.NewAlpha(area)
	draw.Draw(shadow, place, mask, image.Point{}, draw.Src)
	if radius > 0 {
		blurAlpha(shadow, radius)
	}
	scaleAlpha(shadow, s.Opacity)
	draw.DrawMask(dst, area, image.Black, image.Point{}, shadow, area.Min, draw.Over)
}

func scaleAlpha(a *image.Alpha, f float64) {
	for i, v := range a.Pix {
		a.Pix[i] = uint8(math.Round(float64(v) * f))
	}
}

// blurAlpha applies three box-blur passes (approximately Gaussian) to an
// alpha image. Pixels outside the image count as transparent.
func blurAlpha(a *image.Alpha, radius int) {
	w, h := a.Rect.Dx(), a.Rect.Dy()
	buf := make([]uint16, w*h)
	for y := range h {
		for x := range w {
			buf[y*w+x] = uint16(a.Pix[y*a.Stride+x])
		}
	}
	tmp := make([]uint16, len(buf))
	for range 3 {
		boxPass(tmp, buf, w, h, radius, 1, w) // horizontal
		boxPass(buf, tmp, h, w, radius, w, 1) // vertical
	}
	for y := range h {
		for x := range w {
			a.Pix[y*a.Stride+x] = uint8(buf[y*w+x])
		}
	}
}

// boxPass averages 2*radius+1 values along count lines of n values; step
// is the distance between values on a line and lineStep between lines.
func boxPass(dst, src []uint16, n, count, radius, step, lineStep int) {
	window := 2*radius + 1
	for line := range count {
		base := line * lineStep
		at := func(i int) int {
			if i < 0 || i >= n {
				return 0
			}
			return int(src[base+i*step])
		}
		sum := 0
		for i := -radius; i <= radius; i++ {
			sum += at(i)
		}
		for i := range n {
			dst[base+i*step] = uint16((sum + window/2) / window)
			sum += at(i+radius+1) - at(i-radius)
		}
	}
}
