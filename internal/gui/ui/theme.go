package ui

import (
	"fmt"
	"image/color"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// Palette holds the colours of the GTK theme in use, for what goshot draws
// itself with cairo. GTK's own widgets take them from the theme directly.
type Palette struct {
	// Fg is the text and icon colour.
	Fg color.NRGBA
	// Bg is the window and panel background.
	Bg color.NRGBA
	// Base is the background of content views (entries, lists, previews).
	Base color.NRGBA
	// Accent is the selection colour; AccentFg is text on it.
	Accent   color.NRGBA
	AccentFg color.NRGBA
	// Border outlines panels and cards.
	Border color.NRGBA
}

// themeColors maps palette roles to the named colours every GTK theme
// defines (GTK's default theme, Adwaita, Breeze, …). The CSS classes let
// Colors read them through a widget.
var themeColors = []struct {
	class, name string
	field       func(*Palette) *color.NRGBA
}{
	{"goshot-color-fg", "theme_fg_color", func(p *Palette) *color.NRGBA { return &p.Fg }},
	{"goshot-color-bg", "theme_bg_color", func(p *Palette) *color.NRGBA { return &p.Bg }},
	{"goshot-color-base", "theme_base_color", func(p *Palette) *color.NRGBA { return &p.Base }},
	{"goshot-color-accent", "theme_selected_bg_color", func(p *Palette) *color.NRGBA { return &p.Accent }},
	{"goshot-color-accent-fg", "theme_selected_fg_color", func(p *Palette) *color.NRGBA { return &p.AccentFg }},
	{"goshot-color-border", "borders", func(p *Palette) *color.NRGBA { return &p.Border }},
}

// fallbackPalette is used before GTK has a display, which is the case in
// tests: a dark theme.
var fallbackPalette = Palette{
	Fg:       color.NRGBA{R: 0xf2, G: 0xf3, B: 0xf5, A: 0xff},
	Bg:       color.NRGBA{R: 0x24, G: 0x26, B: 0x2b, A: 0xff},
	Base:     color.NRGBA{R: 0x14, G: 0x15, B: 0x18, A: 0xff},
	Accent:   color.NRGBA{R: 0x3d, G: 0x8b, B: 0xff, A: 0xff},
	AccentFg: color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff},
	Border:   color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1c},
}

// palette caches Colors until the theme changes; main thread only.
var palette *Palette

// Colors returns the current theme's palette. It must be called on the
// main thread; before GTK is initialised it returns a dark fallback.
func Colors() Palette {
	if palette != nil {
		return *palette
	}
	if gdk.DisplayGetDefault() == nil {
		return fallbackPalette
	}
	p := fallbackPalette
	for _, c := range themeColors {
		// An unparented label still takes its style from the display's
		// theme and goshot's stylesheet.
		probe := gtk.NewLabel("")
		probe.AddCSSClass(c.class)
		*c.field(&p) = toNRGBA(probe.Color())
	}
	palette = &p
	return p
}

func toNRGBA(c *gdk.RGBA) color.NRGBA {
	to8 := func(v float32) uint8 { return uint8(max(0, min(1, v))*255 + 0.5) }
	return color.NRGBA{R: to8(c.Red()), G: to8(c.Green()), B: to8(c.Blue()), A: to8(c.Alpha())}
}

// WithAlpha returns c with its alpha scaled by a (0–1).
func WithAlpha(c color.NRGBA, a float64) color.NRGBA {
	c.A = uint8(float64(c.A)*a + 0.5)
	return c
}

// CSS returns goshot's stylesheet: shapes and spacing only, with every
// colour taken from the theme's named colours.
func CSS() string {
	css := ""
	for _, c := range themeColors {
		css += fmt.Sprintf(".%s { color: @%s; }\n", c.class, c.name)
	}
	return css + fmt.Sprintf(`
.muted { opacity: 0.65; }
.heading { font-weight: bold; }
.accent { color: @theme_selected_bg_color; }
.error { color: @error_color; }
entry.error { outline: 1px solid @error_color; }
.caption { font-size: smaller; }
.chip {
	background-color: alpha(@theme_bg_color, 0.85);
	color: @theme_fg_color;
	border-radius: 4px;
	padding: 3px 6px;
	font-size: smaller;
}
.chip.pill { border-radius: 999px; padding: 4px 10px; }
.goshot-toolbar {
	background-color: @theme_bg_color;
	border: 1px solid @borders;
	border-radius: %[1]dpx;
	padding: %[2]dpx;
}
.goshot-toolbar button.icon {
	min-width: %[3]dpx;
	min-height: %[3]dpx;
	padding: 0;
	margin-right: %[4]dpx;
	border-radius: %[5]dpx;
	border: none;
	box-shadow: none;
	background: none;
}
.goshot-toolbar button.icon:hover { background-color: alpha(@theme_fg_color, 0.08); }
.goshot-toolbar button.icon:active { background-color: alpha(@theme_fg_color, 0.17); }
.goshot-toolbar button.icon:checked,
.goshot-toolbar button.icon.active {
	background-color: @theme_selected_bg_color;
	color: @theme_selected_fg_color;
}
.goshot-toolbar button.icon:disabled { opacity: 0.25; }
.goshot-toolbar separator {
	min-width: 1px;
	min-height: %[6]dpx;
	margin: 0 %[7]dpx;
	background-color: @borders;
}
.goshot-toolbar.flat-panel { border-radius: 0; }
.goshot-toolbar button.icon.record-stop.active { background-color: #ff3b30; color: #ffffff; }
button.chip { border-radius: 999px; padding: 2px 10px; min-height: 0; }
button.chip:checked {
	background-color: @theme_selected_bg_color;
	color: @theme_selected_fg_color;
}
.qa-pill {
	background-color: @theme_bg_color;
	border: 1px solid @borders;
	border-radius: 999px;
	padding: 3px;
}
.qa-pill button { min-width: 0; min-height: 0; padding: 0; }
.qa-pill button:hover, .qa-pill button:checked { background-color: alpha(@theme_fg_color, 0.12); }
.qa-pill button.close:hover { background-color: alpha(@error_color, 0.88); }
.qa-menu {
	background-color: @theme_bg_color;
	border: 1px solid @borders;
	border-radius: 8px;
	padding: 4px;
	box-shadow: 0 2px 6px alpha(black, 0.35);
}
.qa-menu button { padding: 0 10px; border-radius: 5px; min-height: 0; }
button.countdown { border-radius: 0; background-color: @theme_bg_color; }
`, ToolbarRadiusDp, ToolbarPadDp, ButtonDp, buttonGapDp, ButtonRadiusDp, separatorDp, separatorGapDp)
}

// installTheme installs goshot's stylesheet over the system GTK theme and
// forgets the cached palette when the theme or its light/dark variant
// changes. It must be called on the main thread after gtk.Init.
func installTheme() {
	display := gdk.DisplayGetDefault()
	if display == nil {
		return
	}
	provider := gtk.NewCSSProvider()
	provider.LoadFromString(CSS())
	gtk.StyleContextAddProviderForDisplay(display, provider, gtk.STYLE_PROVIDER_PRIORITY_APPLICATION)

	settings := gtk.SettingsGetDefault()
	if settings == nil {
		return
	}
	forget := func() { palette = nil }
	props := []string{"gtk-theme-name", "gtk-application-prefer-dark-theme"}
	if gtk.GetMinorVersion() >= 20 { // the desktop's light/dark choice, GTK 4.20+
		props = append(props, "gtk-interface-color-scheme")
	}
	for _, prop := range props {
		settings.Connect("notify::"+prop, forget)
	}
}
