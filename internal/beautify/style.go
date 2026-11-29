// Package beautify puts a screenshot on a padded background with rounded
// corners and a drop shadow.
package beautify

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg" // image backgrounds may be JPEG
	_ "image/png"  // image backgrounds may be PNG
	"math"
	"os"
	"strconv"
	"strings"
)

// Background is what the screenshot sits on: Solid, Gradient or Image.
type Background interface {
	// String formats the background as in the config file.
	String() string
	validate() error
}

// Solid is a single colour.
type Solid struct {
	Color color.NRGBA
}

// Gradient is a linear gradient. AngleDeg follows CSS: 0 runs bottom to
// top, 90 left to right, 135 top-left to bottom-right.
type Gradient struct {
	From, To color.NRGBA
	AngleDeg float64
}

// Image is a picture file, scaled to cover the canvas and centred.
type Image struct {
	Path string
}

// Shadow is a soft drop shadow under the screenshot. The zero value means
// no shadow.
type Shadow struct {
	Blur    int     // px
	OffsetY int     // px, positive moves the shadow down
	Opacity float64 // 0–1
}

// IsZero reports whether there is no shadow.
func (s Shadow) IsZero() bool { return s.Opacity == 0 }

// DefaultShadow is the shadow used when one is switched on.
var DefaultShadow = Shadow{Blur: 32, OffsetY: 12, Opacity: 0.45}

// Aspect is the canvas aspect ratio.
type Aspect string

// Aspect ratios. With anything but Auto the padding grows to fit and the
// screenshot stays centred.
const (
	AspectAuto Aspect = "auto"
	Aspect16x9 Aspect = "16:9"
	Aspect4x3  Aspect = "4:3"
	Aspect1x1  Aspect = "1:1"
)

// Aspects lists every aspect ratio in display order.
var Aspects = []Aspect{AspectAuto, Aspect16x9, Aspect4x3, Aspect1x1}

// ratio is width/height, or 0 for Auto.
func (a Aspect) ratio() float64 {
	switch a {
	case Aspect16x9:
		return 16.0 / 9
	case Aspect4x3:
		return 4.0 / 3
	case Aspect1x1:
		return 1
	default:
		return 0
	}
}

// ParseAspect checks an aspect name.
func ParseAspect(s string) (Aspect, error) {
	for _, a := range Aspects {
		if string(a) == s {
			return a, nil
		}
	}
	return "", fmt.Errorf("aspect %q is not auto, 16:9, 4:3 or 1:1", s)
}

// Style describes the whole effect.
type Style struct {
	Background   Background
	Padding      int // px on each side
	CornerRadius int // px, applied to the screenshot
	Shadow       Shadow
	Aspect       Aspect
}

// Limits keep sizes sensible (and allocations bounded).
const (
	MaxPadding = 1024
	MaxRadius  = 512
	MaxBlur    = 256
)

// Validate checks the style on its own; Apply also checks the corner
// radius against the screenshot.
func (s Style) Validate() error {
	var errs []error
	if s.Background == nil {
		errs = append(errs, errors.New("background: missing"))
	} else if err := s.Background.validate(); err != nil {
		errs = append(errs, fmt.Errorf("background: %w", err))
	}
	if s.Padding < 0 || s.Padding > MaxPadding {
		errs = append(errs, fmt.Errorf("padding: %d is outside 0 to %d", s.Padding, MaxPadding))
	}
	if s.CornerRadius < 0 || s.CornerRadius > MaxRadius {
		errs = append(errs, fmt.Errorf("corner radius: %d is outside 0 to %d", s.CornerRadius, MaxRadius))
	}
	if b := s.Shadow.Blur; b < 0 || b > MaxBlur {
		errs = append(errs, fmt.Errorf("shadow blur: %d is outside 0 to %d", b, MaxBlur))
	}
	if o := s.Shadow.OffsetY; o < -MaxBlur || o > MaxBlur {
		errs = append(errs, fmt.Errorf("shadow offset: %d is outside %d to %d", o, -MaxBlur, MaxBlur))
	}
	if o := s.Shadow.Opacity; !(o >= 0 && o <= 1) {
		errs = append(errs, fmt.Errorf("shadow opacity: %v is outside 0 to 1", o))
	}
	if _, err := ParseAspect(string(s.Aspect)); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

// checkRadius rejects a corner radius larger than half the shortest side of
// a screenshot of the given size.
func (s Style) checkRadius(size image.Point) error {
	if limit := min(size.X, size.Y) / 2; s.CornerRadius > limit {
		return fmt.Errorf("corner radius %d is larger than half the screenshot's shortest side (%d)", s.CornerRadius, limit)
	}
	return nil
}

func (Solid) validate() error { return nil }

func (g Gradient) validate() error {
	if math.IsNaN(g.AngleDeg) || math.IsInf(g.AngleDeg, 0) {
		return errors.New("gradient angle is not a number")
	}
	return nil
}

func (i Image) validate() error {
	if i.Path == "" {
		return errors.New("image path is empty")
	}
	f, err := os.Open(i.Path)
	if err != nil {
		return fmt.Errorf("open background image: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, _, err := image.DecodeConfig(f); err != nil {
		return fmt.Errorf("background image %s: %w", i.Path, err)
	}
	return nil
}

// String formats the background as "solid:#RRGGBB".
func (s Solid) String() string { return "solid:" + hex(s.Color) }

// String formats the background as "gradient:#RRGGBB,#RRGGBB,angle".
func (g Gradient) String() string {
	return "gradient:" + hex(g.From) + "," + hex(g.To) + "," + strconv.FormatFloat(g.AngleDeg, 'f', -1, 64)
}

// String formats the background as "image:/path".
func (i Image) String() string { return "image:" + i.Path }

// ParseBackground reads "solid:#RRGGBB", "gradient:from,to,angle" or
// "image:/path".
func ParseBackground(s string) (Background, error) {
	kind, arg, ok := strings.Cut(s, ":")
	if !ok {
		return nil, fmt.Errorf("background %q: want solid:#RRGGBB, gradient:#from,#to,angle or image:/path", s)
	}
	switch kind {
	case "solid":
		c, err := parseHex(arg)
		if err != nil {
			return nil, fmt.Errorf("background %q: %w", s, err)
		}
		return Solid{Color: c}, nil
	case "gradient":
		parts := strings.Split(arg, ",")
		if len(parts) != 3 {
			return nil, fmt.Errorf("background %q: a gradient needs from,to,angle", s)
		}
		from, err := parseHex(parts[0])
		if err != nil {
			return nil, fmt.Errorf("background %q: %w", s, err)
		}
		to, err := parseHex(parts[1])
		if err != nil {
			return nil, fmt.Errorf("background %q: %w", s, err)
		}
		angle, err := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		if err != nil || math.IsNaN(angle) || math.IsInf(angle, 0) {
			return nil, fmt.Errorf("background %q: angle %q is not a number", s, parts[2])
		}
		return Gradient{From: from, To: to, AngleDeg: angle}, nil
	case "image":
		if arg == "" {
			return nil, fmt.Errorf("background %q: image path is empty", s)
		}
		return Image{Path: arg}, nil
	default:
		return nil, fmt.Errorf("background %q: unknown kind %q (solid, gradient or image)", s, kind)
	}
}

func hex(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func parseHex(s string) (color.NRGBA, error) {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[0] != '#' {
		return color.NRGBA{}, fmt.Errorf("colour %q is not #RRGGBB", s)
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return color.NRGBA{}, fmt.Errorf("colour %q is not #RRGGBB", s)
	}
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}, nil
}

// Preset is a named background.
type Preset struct {
	Name       string
	Background Background
}

func rgb(v uint32) color.NRGBA {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

// Presets are the backgrounds offered as swatches.
var Presets = []Preset{
	{"Ocean", Gradient{From: rgb(0x5b8def), To: rgb(0xa855f7), AngleDeg: 135}},
	{"Sunset", Gradient{From: rgb(0xf97316), To: rgb(0xec4899), AngleDeg: 135}},
	{"Mint", Gradient{From: rgb(0x34d399), To: rgb(0x3b82f6), AngleDeg: 135}},
	{"Peach", Gradient{From: rgb(0xfde68a), To: rgb(0xfca5a5), AngleDeg: 135}},
	{"Night", Gradient{From: rgb(0x1e293b), To: rgb(0x4c1d95), AngleDeg: 135}},
	{"Slate", Solid{Color: rgb(0x334155)}},
	{"Snow", Solid{Color: rgb(0xf1f5f9)}},
	{"Ink", Solid{Color: rgb(0x0b0d12)}},
}

// Default is the built-in style.
func Default() Style {
	return Style{
		Background:   Presets[0].Background,
		Padding:      64,
		CornerRadius: 12,
		Shadow:       DefaultShadow,
		Aspect:       AspectAuto,
	}
}
