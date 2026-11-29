package editor

import (
	"fmt"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// HSV is a colour in hue (0-360), saturation and value (0-1), plus alpha
// (0-1). The picker works in HSV so hue survives when saturation or value
// reach zero.
type HSV struct{ H, S, V, A float64 }

// ToHSV converts c to HSV.
func ToHSV(c color.NRGBA) HSV {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	hi, lo := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	d := hi - lo
	out := HSV{V: hi, A: float64(c.A) / 255}
	if hi > 0 {
		out.S = d / hi
	}
	if d == 0 {
		return out
	}
	switch hi {
	case r:
		out.H = 60 * math.Mod((g-b)/d, 6)
	case g:
		out.H = 60 * ((b-r)/d + 2)
	default:
		out.H = 60 * ((r-g)/d + 4)
	}
	if out.H < 0 {
		out.H += 360
	}
	return out
}

// NRGBA converts h to an 8-bit colour.
func (h HSV) NRGBA() color.NRGBA {
	hue := math.Mod(h.H, 360)
	if hue < 0 {
		hue += 360
	}
	c := h.V * h.S
	x := c * (1 - math.Abs(math.Mod(hue/60, 2)-1))
	m := h.V - c
	var r, g, b float64
	switch {
	case hue < 60:
		r, g = c, x
	case hue < 120:
		r, g = x, c
	case hue < 180:
		g, b = c, x
	case hue < 240:
		g, b = x, c
	case hue < 300:
		r, b = x, c
	default:
		r, b = c, x
	}
	to8 := func(v float64) uint8 { return uint8(math.Round(math.Max(0, math.Min(1, v)) * 255)) }
	return color.NRGBA{R: to8(r + m), G: to8(g + m), B: to8(b + m), A: to8(h.A)}
}

// FormatHex renders c as #RRGGBB, or #RRGGBBAA when not opaque.
func FormatHex(c color.NRGBA) string {
	if c.A == 0xff {
		return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
	}
	return fmt.Sprintf("#%02X%02X%02X%02X", c.R, c.G, c.B, c.A)
}

// ParseHex parses #RGB, #RRGGBB or #RRGGBBAA (the # is optional).
func ParseHex(s string) (color.NRGBA, error) {
	h := strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) == 6 {
		h += "ff"
	}
	if len(h) != 8 {
		return color.NRGBA{}, fmt.Errorf("colour %q: want #RGB, #RRGGBB or #RRGGBBAA", s)
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("colour %q: invalid hex digits", s)
	}
	return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, nil
}
