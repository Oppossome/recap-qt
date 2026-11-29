package overlay

import (
	"fmt"
	"image"
	"image/color"

	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// Mode is what the capture screen does with the selected area.
type Mode int

// Capture modes.
const (
	// ModeScreenshot annotates the selection in place, then saves/copies it.
	ModeScreenshot Mode = iota
	// ModeText recognises the selection's text.
	ModeText
	// ModeRecord records the selection.
	ModeRecord
	modeCount
)

// AudioChoice selects the sound sources a recording includes.
type AudioChoice struct {
	System bool // what the computer plays
	Mic    bool // the default microphone
}

var modeInfo = [modeCount]struct {
	label string
	icon  *widget.Icon
	key   key.Name
}{
	ModeScreenshot: {"Screenshot", mustIcon(icons.ImagePhotoCamera), "1"},
	ModeText:       {"Text", mustIcon(icons.EditorTextFields), "2"},
	ModeRecord:     {"Record", mustIcon(icons.AVVideocam), "3"},
}

// Audio toggle shortcuts (Record mode only).
const (
	keySystemAudio key.Name = "A"
	keyMic         key.Name = "M"
)

var (
	systemAudioIcon = mustIcon(icons.AVVolumeUp)
	micIcon         = mustIcon(icons.AVMic)

	chipHover   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14}
	chipOn      = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x2c}
	chipBorder  = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1c}
	chipDisable = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x40}
)

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(fmt.Sprintf("load icon: %v", err))
	}
	return ic
}

// modeBar is the floating bar at the top of the capture screen that picks
// the mode and, for recordings, the audio sources.
type modeBar struct {
	mode            Mode
	audio           AudioChoice
	systemAvailable bool

	modes       [modeCount]widget.Clickable
	system, mic widget.Clickable

	rect image.Rectangle // where the bar was last drawn, in window pixels
}

func newModeBar(in Input) modeBar {
	b := modeBar{audio: in.Audio, systemAvailable: in.SystemAudioAvailable}
	b.setMode(in.Mode)
	b.audio.System = b.audio.System && b.systemAvailable
	return b
}

func (b *modeBar) setMode(m Mode) {
	if m >= 0 && m < modeCount {
		b.mode = m
	}
}

func (b *modeBar) toggleSystem() {
	if b.systemAvailable {
		b.audio.System = !b.audio.System
	}
}

func (b *modeBar) toggleMic() { b.audio.Mic = !b.audio.Mic }

// modeBarKeyFilters are the mode bar's shortcuts for the focused tag.
func modeBarKeyFilters(tag event.Tag) []event.Filter {
	filters := []event.Filter{
		key.Filter{Focus: tag, Name: keySystemAudio},
		key.Filter{Focus: tag, Name: keyMic},
	}
	for _, info := range modeInfo {
		filters = append(filters, key.Filter{Focus: tag, Name: info.key})
	}
	return filters
}

// handleKey applies a shortcut: 1–3 pick the mode; in Record mode A and M
// toggle system audio and the microphone.
func (b *modeBar) handleKey(name key.Name) {
	for i, info := range modeInfo {
		if name == info.key {
			b.setMode(Mode(i))
			return
		}
	}
	if b.mode != ModeRecord {
		return
	}
	switch name {
	case keySystemAudio:
		b.toggleSystem()
	case keyMic:
		b.toggleMic()
	}
}

// update applies clicks from the previous frame.
func (b *modeBar) update(gtx layout.Context) {
	for i := range b.modes {
		if b.modes[i].Clicked(gtx) {
			b.setMode(Mode(i))
		}
	}
	if b.system.Clicked(gtx) {
		b.toggleSystem()
	}
	if b.mic.Clicked(gtx) {
		b.toggleMic()
	}
}

// layout draws the bar centred at the top of the window. Its background
// takes pointer input so clicks on it never start a selection.
func (b *modeBar) layout(gtx layout.Context, th *material.Theme) {
	pad := gtx.Dp(6)
	children := make([]layout.FlexChild, 0, modeCount+3)
	for i, info := range modeInfo {
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return chip(gtx, th, &b.modes[i], info.icon, info.label, b.mode == Mode(i), true, true)
		}))
	}
	if b.mode == ModeRecord {
		children = append(children,
			layout.Rigid(barSeparator),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chip(gtx, th, &b.system, systemAudioIcon, "System audio", b.audio.System, b.systemAvailable, false)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return chip(gtx, th, &b.mic, micIcon, "Mic", b.audio.Mic, true, false)
			}),
		)
	}

	macro := op.Record(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	off := op.Offset(image.Pt(pad, pad)).Push(gtx.Ops)
	dims := layout.Flex{Alignment: layout.Middle}.Layout(cgtx, children...)
	off.Pop()
	call := macro.Stop()

	size := dims.Size.Add(image.Pt(2*pad, 2*pad))
	pos := image.Pt(max(0, (gtx.Constraints.Max.X-size.X)/2), gtx.Dp(16))
	st := op.Offset(pos).Push(gtx.Ops)
	r := image.Rectangle{Max: size}
	b.rect = r.Add(pos)
	radius := gtx.Dp(10)
	ui.FillRRect(gtx.Ops, r, radius, ui.Panel)
	paint.FillShape(gtx.Ops, chipBorder, clip.Stroke{Path: clip.UniformRRect(r, radius).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}.Op())
	swallowPointer(gtx, b, clip.UniformRRect(r, radius))
	call.Add(gtx.Ops)
	st.Pop()
}

func barSeparator(gtx layout.Context) layout.Dimensions {
	w, h := max(1, gtx.Dp(1)), gtx.Dp(22)
	return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		ui.FillRect(gtx.Ops, image.Rect(0, 0, w, h), chipBorder)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

// chip is an icon-and-label button. Modes (accent) show the selected one;
// toggles (light) show which are on.
func chip(gtx layout.Context, th *material.Theme, btn *widget.Clickable, ic *widget.Icon, label string, on, enabled, accent bool) layout.Dimensions {
	fg := ui.Text
	if !enabled {
		gtx = gtx.Disabled()
		fg = chipDisable
	}
	return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(12), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx,
				func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							s := gtx.Dp(18)
							gtx.Constraints = layout.Exact(image.Pt(s, s))
							return ic.Layout(gtx, fg)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Label(th, unit.Sp(13), label)
							l.Color = fg
							l.MaxLines = 1
							return l.Layout(gtx)
						}),
					)
				})
			call := macro.Stop()

			r := image.Rectangle{Max: dims.Size}
			switch {
			case on && accent:
				ui.FillRRect(gtx.Ops, r, gtx.Dp(6), ui.Accent)
			case on:
				ui.FillRRect(gtx.Ops, r, gtx.Dp(6), chipOn)
			case enabled && btn.Hovered():
				ui.FillRRect(gtx.Ops, r, gtx.Dp(6), chipHover)
			}
			if enabled {
				pointer.CursorPointer.Add(gtx.Ops)
			}
			call.Add(gtx.Ops)
			return dims
		})
	})
}

// swallowPointer makes area take pointer input for tag, so it does not
// reach handlers underneath, and discards the events.
func swallowPointer(gtx layout.Context, tag event.Tag, area clip.RRect) {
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
