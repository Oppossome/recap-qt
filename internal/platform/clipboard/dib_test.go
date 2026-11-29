package clipboard

import (
	"encoding/binary"
	"image"
	"image/color"
	"testing"
)

func TestEncodeDIB(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.SetRGBA(0, 0, color.RGBA{1, 2, 3, 255})    // top-left
	img.SetRGBA(1, 1, color.RGBA{10, 20, 30, 255}) // bottom-right

	dib := encodeDIB(img)
	if len(dib) != bitmapInfoHeaderSize+2*2*4 {
		t.Fatalf("len = %d", len(dib))
	}
	le := binary.LittleEndian
	if le.Uint32(dib[0:]) != 40 || int32(le.Uint32(dib[4:])) != 2 || int32(le.Uint32(dib[8:])) != 2 ||
		le.Uint16(dib[12:]) != 1 || le.Uint16(dib[14:]) != 32 || le.Uint32(dib[16:]) != 0 {
		t.Fatalf("bad header: % x", dib[:40])
	}
	pix := dib[40:]
	// Bottom-up: the last row in memory is the top row of the image.
	if got := pix[8:12]; got[0] != 3 || got[1] != 2 || got[2] != 1 || got[3] != 255 {
		t.Errorf("top-left pixel = % x", got)
	}
	if got := pix[4:8]; got[0] != 30 || got[1] != 20 || got[2] != 10 {
		t.Errorf("bottom-right pixel = % x", got)
	}
}
