// Package ui holds helpers shared by goshot's Gio windows.
package ui

import (
	"image"
	"image/color"
	"os"

	"gioui.org/app"
	"gioui.org/font/gofont"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/widget/material"
)

// Run executes fn on a new goroutine while Gio's event loop owns the main
// thread, as required on some platforms. It never returns: the process exits
// with onDone's exit code once fn finishes.
func Run(fn func() error, onDone func(error) int) {
	go func() {
		code := onDone(fn())
		os.Exit(code)
	}()
	app.Main()
}

// Colours shared by goshot windows.
var (
	Accent     = color.NRGBA{R: 0x3d, G: 0x8b, B: 0xff, A: 0xff}
	Panel      = color.NRGBA{R: 0x1f, G: 0x21, B: 0x26, A: 0xf2}
	PanelLight = color.NRGBA{R: 0x33, G: 0x36, B: 0x3d, A: 0xff}
	Text       = color.NRGBA{R: 0xf2, G: 0xf3, B: 0xf5, A: 0xff}
	TextMuted  = color.NRGBA{R: 0xa8, G: 0xad, B: 0xb8, A: 0xff}
	Dim        = color.NRGBA{A: 0x78}
)

// NewTheme returns a dark theme with its own text shaper. Every window needs
// its own theme because shapers are not safe for concurrent use.
func NewTheme() *material.Theme {
	th := material.NewTheme()
	th.Shaper = text.NewShaper(text.WithCollection(gofont.Collection()))
	th.Palette = material.Palette{Bg: Panel, Fg: Text, ContrastBg: Accent, ContrastFg: Text}
	th.TextSize = 14
	return th
}

// FillRect paints r with c.
func FillRect(ops *op.Ops, r image.Rectangle, c color.NRGBA) {
	if r.Empty() {
		return
	}
	paint.FillShape(ops, c, clip.Rect(r).Op())
}

// FillRRect paints a rounded rectangle.
func FillRRect(ops *op.Ops, r image.Rectangle, radius int, c color.NRGBA) {
	paint.FillShape(ops, c, clip.UniformRRect(r, radius).Op(ops))
}

// StrokeRect draws a border of the given width inside r.
func StrokeRect(ops *op.Ops, r image.Rectangle, width int, c color.NRGBA) {
	FillRect(ops, image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+width), c)
	FillRect(ops, image.Rect(r.Min.X, r.Max.Y-width, r.Max.X, r.Max.Y), c)
	FillRect(ops, image.Rect(r.Min.X, r.Min.Y, r.Min.X+width, r.Max.Y), c)
	FillRect(ops, image.Rect(r.Max.X-width, r.Min.Y, r.Max.X, r.Max.Y), c)
}

// DimOutside darkens everything in area except hole.
func DimOutside(ops *op.Ops, area, hole image.Rectangle, c color.NRGBA) {
	hole = hole.Intersect(area)
	if hole.Empty() {
		FillRect(ops, area, c)
		return
	}
	FillRect(ops, image.Rect(area.Min.X, area.Min.Y, area.Max.X, hole.Min.Y), c)
	FillRect(ops, image.Rect(area.Min.X, hole.Max.Y, area.Max.X, area.Max.Y), c)
	FillRect(ops, image.Rect(area.Min.X, hole.Min.Y, hole.Min.X, hole.Max.Y), c)
	FillRect(ops, image.Rect(hole.Max.X, hole.Min.Y, area.Max.X, hole.Max.Y), c)
}
