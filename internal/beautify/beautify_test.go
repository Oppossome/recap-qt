package beautify

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var (
	red   = color.NRGBA{R: 0xff, A: 0xff}
	white = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	blue  = color.NRGBA{B: 0xff, A: 0xff}
)

func shot(w, h int, c color.NRGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(img, img.Rect, image.NewUniform(c), image.Point{}, draw.Src)
	return img
}

func plain(padding, radius int, aspect Aspect) Style {
	return Style{Background: Solid{Color: white}, Padding: padding, CornerRadius: radius, Aspect: aspect}
}

func TestOutputDimensions(t *testing.T) {
	cases := []struct {
		w, h, pad int
		aspect    Aspect
		want      image.Point
	}{
		{100, 50, 10, AspectAuto, image.Pt(120, 70)},
		{101, 51, 0, AspectAuto, image.Pt(101, 51)},
		{100, 50, 10, Aspect1x1, image.Pt(120, 120)},
		{100, 100, 0, Aspect16x9, image.Pt(178, 100)},
		{400, 100, 0, Aspect16x9, image.Pt(400, 225)},
		{99, 99, 7, Aspect4x3, image.Pt(151, 113)},
	}
	for _, c := range cases {
		out, err := Apply(shot(c.w, c.h, red), plain(c.pad, 0, c.aspect))
		if err != nil {
			t.Fatal(err)
		}
		if got := out.Rect.Size(); got != c.want {
			t.Errorf("%dx%d pad %d %s: got %v, want %v", c.w, c.h, c.pad, c.aspect, got, c.want)
		}
		// The screenshot is centred.
		_, at := Layout(image.Pt(c.w, c.h), c.pad, c.aspect)
		if got := px(out, at.X+c.w/2, at.Y+c.h/2); got != red {
			t.Errorf("%dx%d %s: centre is %v", c.w, c.h, c.aspect, got)
		}
	}
}

func TestCornersAreBackgroundAndCentreUntouched(t *testing.T) {
	src := shot(80, 60, red)
	src.Set(40, 30, color.NRGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff})
	out, err := Apply(src, plain(20, 16, AspectAuto))
	if err != nil {
		t.Fatal(err)
	}
	if got := px(out, 20, 20); got != white {
		t.Errorf("top-left corner of the screenshot = %v, want background", got)
	}
	if got := px(out, 20+79, 20+59); got != white {
		t.Errorf("bottom-right corner = %v, want background", got)
	}
	if got := px(out, 60, 50); got != (color.NRGBA{R: 0x12, G: 0x34, B: 0x56, A: 0xff}) {
		t.Errorf("centre pixel changed: %v", got)
	}
	if got := px(out, 20+40, 20); got != red {
		t.Errorf("middle of the top edge = %v, want the screenshot", got)
	}
}

func TestShadowIsDarkerBelowThanAbove(t *testing.T) {
	s := plain(40, 0, AspectAuto)
	s.Shadow = Shadow{Blur: 12, OffsetY: 10, Opacity: 0.8}
	out, err := Apply(shot(100, 60, red), s)
	if err != nil {
		t.Fatal(err)
	}
	above := px(out, 90, 40-6)
	below := px(out, 90, 40+60+6)
	if below.R >= above.R {
		t.Errorf("below %v should be darker than above %v", below, above)
	}
	if far := px(out, 2, 2); far != white {
		t.Errorf("far corner = %v, want untouched background", far)
	}
}

func TestGradientEndpoints(t *testing.T) {
	s := Style{Background: Gradient{From: red, To: blue, AngleDeg: 90}, Aspect: AspectAuto}
	out, err := Apply(shot(1, 1, white), Style{Background: s.Background, Padding: 100, Aspect: AspectAuto})
	if err != nil {
		t.Fatal(err)
	}
	if got := px(out, 0, 100); got.R < 0xf0 || got.B > 0x10 {
		t.Errorf("left edge = %v, want red", got)
	}
	if got := px(out, out.Rect.Max.X-1, 100); got.B < 0xf0 || got.R > 0x10 {
		t.Errorf("right edge = %v, want blue", got)
	}
	// Linear-light interpolation keeps the midpoint bright.
	if mid := px(out, out.Rect.Dx()/2, 100); mid.R < 0xb0 || mid.B < 0xb0 {
		t.Errorf("midpoint = %v, want a bright purple", mid)
	}

	diag, err := Apply(shot(1, 1, white), Style{Background: Gradient{From: red, To: blue, AngleDeg: 135}, Padding: 50, Aspect: AspectAuto})
	if err != nil {
		t.Fatal(err)
	}
	if tl, br := px(diag, 0, 0), px(diag, 100, 100); tl.R < 0xf0 || br.B < 0xf0 {
		t.Errorf("135°: top-left %v, bottom-right %v", tl, br)
	}
}

func TestImageBackgroundCovers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bg.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, shot(10, 40, blue)); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	out, err := Apply(shot(10, 10, red), Style{Background: Image{Path: path}, Padding: 20, Aspect: AspectAuto})
	if err != nil {
		t.Fatal(err)
	}
	if got := px(out, 0, 0); got != blue {
		t.Errorf("corner = %v, want the background image", got)
	}
}

func TestValidation(t *testing.T) {
	cases := []struct {
		name string
		s    Style
		want string
	}{
		{"negative padding", plain(-1, 0, AspectAuto), "padding"},
		{"negative radius", plain(0, -2, AspectAuto), "corner radius"},
		{"bad aspect", plain(0, 0, "3:2"), "aspect"},
		{"no background", Style{Aspect: AspectAuto}, "background"},
		{"bad opacity", Style{Background: Solid{}, Aspect: AspectAuto, Shadow: Shadow{Opacity: 2}}, "opacity"},
		{"negative blur", Style{Background: Solid{}, Aspect: AspectAuto, Shadow: Shadow{Blur: -1, Opacity: 0.5}}, "blur"},
		{"missing image", Style{Background: Image{Path: "/nonexistent/bg.png"}, Aspect: AspectAuto}, "background image"},
	}
	for _, c := range cases {
		err := c.s.Validate()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want an error about %q", c.name, err, c.want)
		}
	}
	if err := Default().Validate(); err != nil {
		t.Errorf("default: %v", err)
	}
	if _, err := Apply(shot(20, 10, red), plain(0, 6, AspectAuto)); err == nil || !strings.Contains(err.Error(), "half") {
		t.Errorf("radius larger than half the shortest side: %v", err)
	}
}

func TestBackgroundRoundTrip(t *testing.T) {
	for _, s := range []string{
		"solid:#112233",
		"gradient:#5b8def,#a855f7,135",
		"gradient:#000000,#ffffff,-22.5",
		"image:/home/me/bg.jpg",
	} {
		bg, err := ParseBackground(s)
		if err != nil {
			t.Errorf("%s: %v", s, err)
			continue
		}
		if got := bg.String(); got != s {
			t.Errorf("round trip %s -> %s", s, got)
		}
	}
	for _, bad := range []string{"", "solid", "solid:red", "gradient:#000000,#ffffff", "gradient:#000000,#ffffff,x", "image:", "video:/x"} {
		if _, err := ParseBackground(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
	for _, p := range Presets {
		if _, err := ParseBackground(p.Background.String()); err != nil {
			t.Errorf("preset %s: %v", p.Name, err)
		}
	}
}

func TestScaled(t *testing.T) {
	s := Default().Scaled(0.5)
	if s.Padding != 32 || s.CornerRadius != 6 || s.Shadow.Blur != 16 || s.Shadow.Opacity != DefaultShadow.Opacity {
		t.Errorf("scaled: %+v", s)
	}
}

// px reads an opaque pixel as NRGBA.
func px(img *image.RGBA, x, y int) color.NRGBA {
	c := img.RGBAAt(x, y)
	return color.NRGBA(c)
}
