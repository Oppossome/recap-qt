package editor

import (
	"image/color"
	"math"
	"testing"
)

func TestHSVRoundTripsEveryPaletteColour(t *testing.T) {
	colours := append([]color.NRGBA{{A: 255}, {R: 255, G: 255, B: 255, A: 128}, {R: 12, G: 200, B: 77, A: 3}}, Palette...)
	for _, c := range colours {
		if got := ToHSV(c).NRGBA(); got != c {
			t.Errorf("%v -> %+v -> %v", c, ToHSV(c), got)
		}
	}
}

func TestHSVKnownValues(t *testing.T) {
	cases := []struct {
		c    color.NRGBA
		want HSV
	}{
		{color.NRGBA{R: 255, A: 255}, HSV{0, 1, 1, 1}},
		{color.NRGBA{G: 255, A: 255}, HSV{120, 1, 1, 1}},
		{color.NRGBA{B: 255, A: 255}, HSV{240, 1, 1, 1}},
		{color.NRGBA{R: 255, B: 255, A: 255}, HSV{300, 1, 1, 1}},
		{color.NRGBA{R: 128, G: 128, B: 128, A: 255}, HSV{0, 0, 128.0 / 255, 1}},
	}
	for _, c := range cases {
		got := ToHSV(c.c)
		if math.Abs(got.H-c.want.H) > 1e-9 || math.Abs(got.S-c.want.S) > 1e-9 || math.Abs(got.V-c.want.V) > 1e-9 {
			t.Errorf("ToHSV(%v) = %+v, want %+v", c.c, got, c.want)
		}
	}
	if got := (HSV{H: 360 + 120, S: 1, V: 1, A: 1}).NRGBA(); got != (color.NRGBA{G: 255, A: 255}) {
		t.Errorf("hue wraps: %v", got)
	}
}

func TestHex(t *testing.T) {
	for in, want := range map[string]color.NRGBA{
		"#ff3b30":   {R: 0xff, G: 0x3b, B: 0x30, A: 0xff},
		"FF3B30":    {R: 0xff, G: 0x3b, B: 0x30, A: 0xff},
		"#f00":      {R: 0xff, A: 0xff},
		"#0a84ff80": {R: 0x0a, G: 0x84, B: 0xff, A: 0x80},
		" #000 ":    {A: 0xff},
	} {
		got, err := ParseHex(in)
		if err != nil || got != want {
			t.Errorf("ParseHex(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "#12", "#12345", "#gggggg", "#123456789"} {
		if _, err := ParseHex(bad); err == nil {
			t.Errorf("ParseHex(%q): expected error", bad)
		}
	}
	if got := FormatHex(color.NRGBA{R: 0xff, G: 0x3b, B: 0x30, A: 0xff}); got != "#FF3B30" {
		t.Errorf("opaque: %s", got)
	}
	if got := FormatHex(color.NRGBA{R: 1, G: 2, B: 3, A: 4}); got != "#01020304" {
		t.Errorf("translucent: %s", got)
	}
}
