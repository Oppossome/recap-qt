package ui

import (
	"fmt"
	"image/color"
	"strings"
	"sync"

	qt "github.com/mappu/miqt/qt6"
)

// Palette holds the colours of the system theme, for what recap-qt draws
// itself and for its stylesheet. Qt's own widgets take them from the
// application palette directly.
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
	// Danger marks errors.
	Danger color.NRGBA
}

// Surface is the background of group cards: Bg tinted slightly towards Fg.
func (p Palette) Surface() color.NRGBA { return Mix(p.Bg, p.Fg, 0.05) }

// SurfaceHover is Surface one step further towards Fg.
func (p Palette) SurfaceHover() color.NRGBA { return Mix(p.Bg, p.Fg, 0.10) }

// Muted is secondary text.
func (p Palette) Muted() color.NRGBA { return WithAlpha(p.Fg, 0.62) }

// Dark reports whether the palette is a dark theme.
func (p Palette) Dark() bool { return luma(p.Bg) < luma(p.Fg) }

// fallbackPalette is used before the QApplication exists: a dark theme.
var fallbackPalette = Palette{
	Fg:       color.NRGBA{R: 0xf2, G: 0xf3, B: 0xf5, A: 0xff},
	Bg:       color.NRGBA{R: 0x24, G: 0x26, B: 0x2b, A: 0xff},
	Base:     color.NRGBA{R: 0x14, G: 0x15, B: 0x18, A: 0xff},
	Accent:   color.NRGBA{R: 0x3d, G: 0x8b, B: 0xff, A: 0xff},
	AccentFg: color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff},
	Border:   color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1c},
	Danger:   color.NRGBA{R: 0xff, G: 0x6b, B: 0x6b, A: 0xff},
}

// Colors returns the current theme's palette. It must be called on the
// main thread.
func Colors() Palette {
	if qt.QCoreApplication_Instance() == nil {
		return fallbackPalette
	}
	qp := qt.QGuiApplication_Palette()
	role := func(r qt.QPalette__ColorRole) color.NRGBA { return NRGBA(qp.Color(qt.QPalette__Active, r)) }
	p := Palette{
		Fg:       role(qt.QPalette__WindowText),
		Bg:       role(qt.QPalette__Window),
		Base:     role(qt.QPalette__Base),
		Accent:   role(qt.QPalette__Highlight),
		AccentFg: role(qt.QPalette__HighlightedText),
	}
	p.Border = WithAlpha(p.Fg, 0.11)
	p.Danger = color.NRGBA{R: 0xe0, G: 0x1b, B: 0x24, A: 0xff}
	if p.Dark() {
		p.Danger = fallbackPalette.Danger
	}
	return p
}

// WithAlpha returns c with its alpha scaled by a (0–1).
func WithAlpha(c color.NRGBA, a float64) color.NRGBA {
	c.A = uint8(float64(c.A)*a + 0.5)
	return c
}

// Mix blends a towards b by t (0–1), alpha included.
func Mix(a, b color.NRGBA, t float64) color.NRGBA {
	m := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: m(a.A, b.A)}
}

func luma(c color.NRGBA) float64 {
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

// CSS formats c for a Qt stylesheet.
func CSS(c color.NRGBA) string {
	return fmt.Sprintf("rgba(%d, %d, %d, %d)", c.R, c.G, c.B, c.A)
}

var (
	stylesMu sync.Mutex
	styles   []func(Palette) string
	app      *qt.QApplication
)

// AddStyle registers a stylesheet fragment built from the palette. Packages
// with styled widgets (such as kit) call it from init; the fragments are
// rebuilt whenever the system theme changes.
func AddStyle(f func(Palette) string) {
	stylesMu.Lock()
	defer stylesMu.Unlock()
	styles = append(styles, f)
}

// Stylesheet returns recap-qt's stylesheet for p: the base rules and every
// registered fragment.
func Stylesheet(p Palette) string {
	stylesMu.Lock()
	defer stylesMu.Unlock()
	var b strings.Builder
	b.WriteString(baseStyle(p))
	for _, f := range styles {
		b.WriteString(f(p))
	}
	return b.String()
}

// baseStyle holds rules that apply to plain Qt widgets everywhere.
func baseStyle(p Palette) string {
	return fmt.Sprintf(`
QToolTip { color: %[1]s; background: %[2]s; border: 1px solid %[3]s; border-radius: 6px; padding: 4px 6px; }
QLineEdit { background: %[4]s; border: 1px solid %[3]s; border-radius: 8px; padding: 0 8px; min-height: 30px; selection-background-color: %[5]s; }
QLineEdit:focus { border: 1px solid %[5]s; }
QScrollArea { background: transparent; border: none; }
`, CSS(p.Fg), CSS(p.Bg), CSS(p.Border), CSS(p.Base), CSS(p.Accent))
}

// installTheme selects the Fusion style, which looks the same on every
// platform while taking its colours from the system palette, applies the
// stylesheet and reapplies it when the system theme changes.
func installTheme(a *qt.QApplication) {
	app = a
	qt.QApplication_SetStyleWithStyle("Fusion")
	applyStylesheet()
	a.OnEvent(func(super func(*qt.QEvent) bool, ev *qt.QEvent) bool {
		if ev.Type() == qt.QEvent__ApplicationPaletteChange {
			applyStylesheet()
		}
		return super(ev)
	})
}

// applyStylesheet rebuilds the stylesheet from the current palette.
func applyStylesheet() {
	if app != nil {
		app.SetStyleSheet(Stylesheet(Colors()))
	}
}
