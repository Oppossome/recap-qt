package tray

import "testing"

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
