package ocr

import (
	"image"
	"image/draw"

	xdraw "golang.org/x/image/draw"
)

// upscaleBelow is the height under which captures are upscaled: tesseract
// recognises small screen text much better at twice the size.
const upscaleBelow = 1000

// Preprocess prepares img for tesseract: greyscale, upscaled 2× when small,
// and inverted when the text is light on dark. It returns the prepared
// image (origin 0,0) and the upscale factor.
func Preprocess(img image.Image) (*image.Gray, int) {
	b := img.Bounds()
	scale := upscaleFactor(b.Size())
	gray := image.NewGray(image.Rect(0, 0, b.Dx()*scale, b.Dy()*scale))
	if scale == 1 {
		draw.Draw(gray, gray.Rect, img, b.Min, draw.Src)
	} else {
		// Scale in colour first so Catmull-Rom works on full precision.
		rgba := image.NewRGBA(gray.Rect)
		xdraw.CatmullRom.Scale(rgba, rgba.Rect, img, b, xdraw.Src, nil)
		draw.Draw(gray, gray.Rect, rgba, image.Point{}, draw.Src)
	}
	if isDark(gray) {
		invert(gray)
	}
	return gray, scale
}

func upscaleFactor(size image.Point) int {
	if size.Y < upscaleBelow {
		return 2
	}
	return 1
}

// isDark reports whether the mean luminance is below half, which on
// screenshots means light text on a dark background (dark mode).
func isDark(g *image.Gray) bool {
	if len(g.Pix) == 0 {
		return false
	}
	var sum uint64
	for y := range g.Rect.Dy() {
		row := g.Pix[y*g.Stride : y*g.Stride+g.Rect.Dx()]
		for _, v := range row {
			sum += uint64(v)
		}
	}
	mean := sum / uint64(g.Rect.Dx()*g.Rect.Dy())
	return mean < 128
}

func invert(g *image.Gray) {
	for y := range g.Rect.Dy() {
		row := g.Pix[y*g.Stride : y*g.Stride+g.Rect.Dx()]
		for i, v := range row {
			row[i] = 0xff - v
		}
	}
}
