package clipboard

import (
	"encoding/binary"
	"image"
	"image/draw"
)

const bitmapInfoHeaderSize = 40

// encodeDIB returns a packed CF_DIB: a BITMAPINFOHEADER followed by bottom-up
// 32-bit BGRA rows. The alpha byte is written but most consumers ignore it.
func encodeDIB(src image.Image) []byte {
	b := src.Bounds()
	rgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Rect, src, b.Min, draw.Src)
	w, h := rgba.Rect.Dx(), rgba.Rect.Dy()

	out := make([]byte, bitmapInfoHeaderSize+w*h*4)
	le := binary.LittleEndian
	le.PutUint32(out[0:], bitmapInfoHeaderSize)
	le.PutUint32(out[4:], uint32(int32(w)))
	le.PutUint32(out[8:], uint32(int32(h))) // positive: bottom-up
	le.PutUint16(out[12:], 1)               // planes
	le.PutUint16(out[14:], 32)              // bits per pixel
	// compression (BI_RGB = 0), size, resolution and palette fields stay zero
	// except biSizeImage, which some readers require.
	le.PutUint32(out[20:], uint32(w*h*4))

	pix := out[bitmapInfoHeaderSize:]
	for y := range h {
		srcRow := rgba.Pix[y*rgba.Stride : y*rgba.Stride+w*4]
		dstRow := pix[(h-1-y)*w*4 : (h-y)*w*4]
		for x := 0; x < w*4; x += 4 {
			dstRow[x] = srcRow[x+2]
			dstRow[x+1] = srcRow[x+1]
			dstRow[x+2] = srcRow[x]
			dstRow[x+3] = srcRow[x+3]
		}
	}
	return out
}
