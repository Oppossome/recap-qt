package ui

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/Oppossome/goshot/internal/gui/ui/uitest"
	"github.com/diamondburned/gotk4/pkg/cairo"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func TestCSSUsesToolbarMetrics(t *testing.T) {
	css := CSS()
	for _, want := range []string{
		"min-width: 34px",  // ButtonDp
		"min-height: 24px", // separatorDp
		"border-radius: 10px",
		"@theme_selected_bg_color",
		".goshot-color-fg { color: @theme_fg_color; }",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("CSS() lacks %q", want)
		}
	}
	if strings.Contains(css, "%!") {
		t.Errorf("CSS() has a formatting error:\n%s", css)
	}
}

// TestCSSFollowsTheTheme guards against hard-coded colours creeping back
// into the stylesheet for what the theme should colour.
func TestCSSFollowsTheTheme(t *testing.T) {
	css := CSS()
	for _, banned := range []string{"window.goshot", "#8fb8ff", "rgba("} {
		if strings.Contains(css, banned) {
			t.Errorf("CSS() contains %q; colours must come from the theme", banned)
		}
	}
}

func TestWithAlpha(t *testing.T) {
	got := WithAlpha(color.NRGBA{R: 1, G: 2, B: 3, A: 200}, 0.5)
	if want := (color.NRGBA{R: 1, G: 2, B: 3, A: 100}); got != want {
		t.Errorf("WithAlpha = %v, want %v", got, want)
	}
}

func TestColorsFallBackWithoutDisplay(t *testing.T) {
	// Tests run without gtk.Init, so there is no display to read from.
	if got := Colors(); got != fallbackPalette {
		t.Errorf("Colors() = %+v, want the fallback palette", got)
	}
}

func TestRasterIconFillsWithColour(t *testing.T) {
	fg := color.NRGBA{R: 0xff, A: 0xff}
	img, err := RasterIcon(icons.NavigationClose, 24, fg)
	if err != nil {
		t.Fatal(err)
	}
	if img.Bounds() != image.Rect(0, 0, 24, 24) {
		t.Fatalf("bounds = %v", img.Bounds())
	}
	var opaque int
	for y := range 24 {
		for x := range 24 {
			c := img.RGBAAt(x, y)
			if c.A == 0xff {
				opaque++
				if c.R != 0xff || c.G != 0 || c.B != 0 {
					t.Fatalf("pixel (%d,%d) = %v, want red", x, y, c)
				}
			}
		}
	}
	if opaque == 0 {
		t.Error("icon drew no opaque pixels")
	}
}

func TestFillRRectStaysInside(t *testing.T) {
	s := cairo.CreateImageSurface(cairo.FormatARGB32, 40, 40)
	cr := cairo.Create(s)
	FillRRect(cr, image.Rect(10, 10, 30, 30), 6, color.NRGBA{G: 0xff, A: 0xff})
	s.Flush()
	got := uitest.SurfaceImage(s)
	if c := got.RGBAAt(20, 20); c.G != 0xff || c.A != 0xff {
		t.Errorf("centre = %v, want green", c)
	}
	if c := got.RGBAAt(10, 10); c.A != 0 {
		t.Errorf("rounded corner = %v, want transparent", c)
	}
	if c := got.RGBAAt(5, 20); c.A != 0 {
		t.Errorf("outside = %v, want transparent", c)
	}
}

func TestDimOutsideLeavesHole(t *testing.T) {
	s := cairo.CreateImageSurface(cairo.FormatARGB32, 30, 30)
	cr := cairo.Create(s)
	DimOutside(cr, image.Rect(0, 0, 30, 30), image.Rect(10, 10, 20, 20), color.NRGBA{A: 0xff})
	s.Flush()
	got := uitest.SurfaceImage(s)
	if c := got.RGBAAt(15, 15); c.A != 0 {
		t.Errorf("hole = %v, want transparent", c)
	}
	for _, p := range []image.Point{{2, 2}, {15, 2}, {2, 15}, {25, 15}, {15, 25}} {
		if c := got.RGBAAt(p.X, p.Y); c.A != 0xff {
			t.Errorf("outside %v = %v, want opaque", p, c)
		}
	}
}
