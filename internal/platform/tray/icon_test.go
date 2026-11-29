package tray

import (
	"bytes"
	"encoding/binary"
	"image/png"
	"testing"
)

func TestIconImageHasExpectedShape(t *testing.T) {
	img := iconImage(64)
	if c := img.RGBAAt(32, 32); c.R != 0xff || c.G != 0xff || c.B != 0xff {
		t.Errorf("centre dot = %v, want white", c)
	}
	// Between the centre dot (radius 6.4) and the ring's hole (radius 14).
	if c := img.RGBAAt(32, 32+10); c.B != 0xff || c.R > 0x80 {
		t.Errorf("gap between dot and ring = %v, want blue", c)
	}
	if c := img.RGBAAt(0, 0); c.A != 0 {
		t.Errorf("rounded corner = %v, want transparent", c)
	}
}

func TestIconICO(t *testing.T) {
	data, err := iconICO(16, 32, 256)
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	if le.Uint16(data[0:]) != 0 || le.Uint16(data[2:]) != 1 || le.Uint16(data[4:]) != 3 {
		t.Fatalf("bad header % x", data[:6])
	}
	for i, want := range []int{16, 32, 256} {
		e := data[6+16*i:]
		w := int(e[0])
		if w == 0 {
			w = 256
		}
		size, off := le.Uint32(e[8:]), le.Uint32(e[12:])
		img, err := png.Decode(bytes.NewReader(data[off : off+size]))
		if err != nil || w != want || img.Bounds().Dx() != want {
			t.Fatalf("entry %d: width byte %d, png %v, err %v", i, w, img.Bounds(), err)
		}
	}
}
