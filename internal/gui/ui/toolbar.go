package ui

import (
	"image"
	"image/color"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
)

// Toolbar colours shared by the capture toolbar, the capture mode bar and
// the recording bar.
var (
	ToolbarBg     = color.NRGBA{R: 0x24, G: 0x26, B: 0x2b, A: 0xff}
	ToolbarBorder = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1c}
	ButtonHover   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14}
	ButtonActive  = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x2c}
	SeparatorFg   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x20}
	DisabledFg    = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x40}
)

// Toolbar metrics in dp.
const (
	ToolbarPadDp    = 6
	ToolbarRadiusDp = 10
	ButtonDp        = 34
	IconDp          = 20
	ButtonRadiusDp  = 6
	separatorDp     = 24
	separatorGapDp  = 6
	buttonGapDp     = 2
)

// ToolbarPanel draws a toolbar's rounded background and outline in r.
func ToolbarPanel(gtx layout.Context, r image.Rectangle) {
	radius := gtx.Dp(ToolbarRadiusDp)
	FillRRect(gtx.Ops, r, radius, ToolbarBg)
	StrokeRRect(gtx, r, radius, ToolbarBorder)
}

// StrokeRRect draws a 1dp outline along the rounded rectangle r.
func StrokeRRect(gtx layout.Context, r image.Rectangle, radius int, c color.NRGBA) {
	stroke := clip.Stroke{Path: clip.UniformRRect(r, radius).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}
	paint.FillShape(gtx.Ops, c, stroke.Op())
}

// Separator draws a vertical divider between toolbar groups.
func Separator(gtx layout.Context) layout.Dimensions {
	w, h := max(1, gtx.Dp(1)), gtx.Dp(separatorDp)
	return layout.Inset{Left: unit.Dp(separatorGapDp), Right: unit.Dp(separatorGapDp)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		FillRect(gtx.Ops, image.Rect(0, 0, w, h), SeparatorFg)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

// IconButtonStyle selects how IconButton draws.
type IconButtonStyle struct {
	// Active fills the button with Fill (Accent when unset).
	Active  bool
	Enabled bool
	Fill    color.NRGBA
	// Fg is the icon colour; Text when unset.
	Fg color.NRGBA
}

// IconButton draws a square toolbar button with a centred icon.
func IconButton(gtx layout.Context, btn *widget.Clickable, icon *widget.Icon, s IconButtonStyle) layout.Dimensions {
	size := gtx.Dp(ButtonDp)
	fg := s.Fg
	if fg == (color.NRGBA{}) {
		fg = Text
	}
	fill := s.Fill
	if fill == (color.NRGBA{}) {
		fill = Accent
	}
	if !s.Enabled {
		gtx = gtx.Disabled()
		fg = DisabledFg
	}
	return layout.Inset{Right: unit.Dp(buttonGapDp)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size, size))
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			r := image.Rectangle{Max: image.Pt(size, size)}
			switch {
			case s.Active:
				FillRRect(gtx.Ops, r, gtx.Dp(ButtonRadiusDp), fill)
			case s.Enabled && btn.Hovered():
				FillRRect(gtx.Ops, r, gtx.Dp(ButtonRadiusDp), ButtonHover)
			}
			if s.Enabled {
				pointer.CursorPointer.Add(gtx.Ops)
			}
			iconSize := gtx.Dp(IconDp)
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints = layout.Exact(image.Pt(iconSize, iconSize))
				return icon.Layout(gtx, fg)
			})
		})
	})
}

// SwallowPointer makes area take pointer input for tag, so it does not
// reach handlers underneath, and discards the events.
func SwallowPointer(gtx layout.Context, tag event.Tag, area clip.RRect) {
	st := area.Push(gtx.Ops)
	pointer.CursorDefault.Add(gtx.Ops)
	event.Op(gtx.Ops, tag)
	st.Pop()
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Drag | pointer.Release}); !ok {
			return
		}
	}
}
