package render

import "image"

// Redaction strengths scale with the region so small and large areas are
// both unreadable.
func blurRadius(r image.Rectangle) int {
	return max(6, min(24, min(r.Dx(), r.Dy())/6))
}

func pixelBlock(r image.Rectangle) int {
	return max(6, min(32, min(r.Dx(), r.Dy())/8))
}

// blur applies three box-blur passes (approximately Gaussian) to area,
// sampling only pixels inside area.
func blur(dst *image.RGBA, area image.Rectangle) {
	area = area.Intersect(dst.Rect)
	if area.Dx() < 2 || area.Dy() < 2 {
		return
	}
	radius := blurRadius(area)
	w, h := area.Dx(), area.Dy()
	buf := make([]uint8, w*h*4)
	for y := range h {
		copy(buf[y*w*4:(y+1)*w*4], dst.Pix[dst.PixOffset(area.Min.X, area.Min.Y+y):])
	}
	tmp := make([]uint8, len(buf))
	for range 3 {
		boxPass(tmp, buf, w, h, radius, 4, w*4) // horizontal
		boxPass(buf, tmp, h, w, radius, w*4, 4) // vertical
	}
	for y := range h {
		copy(dst.Pix[dst.PixOffset(area.Min.X, area.Min.Y+y):], buf[y*w*4:(y+1)*w*4])
	}
}

// boxPass blurs lines of n pixels. step is the byte distance between pixels
// along a line and lineStep the distance between lines; count is the number
// of lines. Edges are clamped.
func boxPass(dst, src []uint8, n, count, radius, step, lineStep int) {
	window := 2*radius + 1
	for line := range count {
		base := line * lineStep
		for ch := range 4 {
			at := func(i int) int { return int(src[base+max(0, min(n-1, i))*step+ch]) }
			sum := 0
			for i := -radius; i <= radius; i++ {
				sum += at(i)
			}
			for i := range n {
				dst[base+i*step+ch] = uint8(sum / window)
				sum += at(i+radius+1) - at(i-radius)
			}
		}
	}
}

// pixelate replaces area with block averages.
func pixelate(dst *image.RGBA, area image.Rectangle) {
	area = area.Intersect(dst.Rect)
	if area.Empty() {
		return
	}
	block := pixelBlock(area)
	for by := area.Min.Y; by < area.Max.Y; by += block {
		for bx := area.Min.X; bx < area.Max.X; bx += block {
			cell := image.Rect(bx, by, bx+block, by+block).Intersect(area)
			var sum [4]int
			for y := cell.Min.Y; y < cell.Max.Y; y++ {
				row := dst.Pix[dst.PixOffset(cell.Min.X, y):]
				for x := 0; x < cell.Dx(); x++ {
					for ch := range 4 {
						sum[ch] += int(row[x*4+ch])
					}
				}
			}
			n := cell.Dx() * cell.Dy()
			var avg [4]uint8
			for ch := range 4 {
				avg[ch] = uint8(sum[ch] / n)
			}
			for y := cell.Min.Y; y < cell.Max.Y; y++ {
				row := dst.Pix[dst.PixOffset(cell.Min.X, y):]
				for x := 0; x < cell.Dx(); x++ {
					copy(row[x*4:x*4+4], avg[:])
				}
			}
		}
	}
}
