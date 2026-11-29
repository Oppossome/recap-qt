package quickaccess

import (
	"image"

	xdraw "golang.org/x/image/draw"
)

const (
	backdropPx      = 32 // the backdrop is computed at this size and stretched
	backdropRadius  = 2  // box blur radius, in backdrop pixels
	backdropPasses  = 3  // three box blurs approximate a Gaussian
	backdropDimming = 55 // percent of the original brightness kept
)

// backdrop returns a tiny, heavily blurred and darkened version of src.
// Stretched behind the capture, it fills the letterbox space around images
// whose aspect ratio differs from the popup's. Distortion from stretching
// is invisible after the blur, so the aspect ratio is not kept.
func backdrop(src *image.RGBA) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, backdropPx, backdropPx))
	xdraw.ApproxBiLinear.Scale(dst, dst.Rect, src, src.Bounds(), xdraw.Src, nil)
	for range backdropPasses {
		boxBlur(dst, backdropRadius)
	}
	for i := range dst.Pix {
		if i%4 != 3 { // keep alpha
			dst.Pix[i] = uint8(int(dst.Pix[i]) * backdropDimming / 100)
		}
	}
	return dst
}

// boxBlur blurs img in place with a (2r+1)-wide box, horizontally then
// vertically, clamping at the edges.
func boxBlur(img *image.RGBA, r int) {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	tmp := make([]uint8, len(img.Pix))
	blurPass(img.Pix, tmp, w, h, r, 4, img.Stride) // horizontal
	blurPass(tmp, img.Pix, h, w, r, img.Stride, 4) // vertical
}

// blurPass averages n pixels along each of lines lines. step is the byte
// distance between neighbours on a line, lineStep between lines.
func blurPass(src, dst []uint8, n, lines, r, step, lineStep int) {
	for l := range lines {
		base := l * lineStep
		for i := range n {
			var sum [4]int
			for k := i - r; k <= i+r; k++ {
				off := base + min(max(k, 0), n-1)*step
				for c := range 4 {
					sum[c] += int(src[off+c])
				}
			}
			off := base + i*step
			for c := range 4 {
				dst[off+c] = uint8(sum[c] / (2*r + 1))
			}
		}
	}
}
