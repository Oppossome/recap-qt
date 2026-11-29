package editor

import (
	"image"
	"image/color"
	"log/slog"

	"gioui.org/font"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Oppossome/goshot/internal/annotate"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

// DrawShapeSelection outlines the selected shape and draws its handles.
func DrawShapeSelection(gtx layout.Context, ctrl *Controller, v Viewport) {
	shape, ok := ctrl.SelectedShape()
	if !ok {
		return
	}
	r := v.RectToScreen(shape.Bounds()).Inset(-gtx.Dp(3))
	ui.StrokeRect(gtx.Ops, r, max(1, gtx.Dp(1)), ui.Accent)
	for _, h := range shape.Handles() {
		DrawHandle(gtx, v.ToScreen(h))
	}
}

// DrawHandle draws a square drag handle centred on c (window pixels).
func DrawHandle(gtx layout.Context, c annotate.Point) {
	hs := gtx.Dp(5)
	box := image.Rect(int(c.X)-hs, int(c.Y)-hs, int(c.X)+hs, int(c.Y)+hs)
	ui.FillRect(gtx.Ops, box, ui.Accent)
	ui.FillRect(gtx.Ops, box.Inset(max(1, gtx.Dp(1.5))), ui.Text)
}

// HandleKeys processes the annotation shortcuts for the focused tag and
// returns any finishing action. Esc first closes an open toolbar popover,
// then finishes text, cancels a drag or deselects; with nothing left to
// escape it cancels.
func HandleKeys(gtx layout.Context, tag event.Tag, ctrl *Controller, tb *Toolbar) Action {
	filters := []event.Filter{
		// Gio drops focus from tags that do not declare themselves focusable.
		key.FocusFilter{Target: tag},
		key.Filter{Focus: tag, Name: key.NameEscape},
		key.Filter{Focus: tag, Name: key.NameReturn},
		key.Filter{Focus: tag, Name: key.NameEnter},
		key.Filter{Focus: tag, Name: key.NameDeleteBackward},
		key.Filter{Focus: tag, Name: key.NameDeleteForward},
		key.Filter{Focus: tag, Name: "Z", Required: key.ModShortcut, Optional: key.ModShift},
		key.Filter{Focus: tag, Name: "Y", Required: key.ModShortcut},
		key.Filter{Focus: tag, Name: "C", Required: key.ModShortcut},
		key.Filter{Focus: tag, Name: "S", Required: key.ModShortcut},
		key.Filter{Focus: tag, Name: "P", Required: key.ModShortcut},
		key.Filter{Focus: tag, Name: ",", Required: key.ModShortcut | key.ModShift},
		key.Filter{Focus: tag, Name: ".", Required: key.ModShortcut | key.ModShift},
	}
	for _, t := range tools {
		filters = append(filters, key.Filter{Focus: tag, Name: key.Name(t.key)})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			return ActionNone
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press {
			continue
		}
		if ke.Modifiers.Contain(key.ModShortcut) {
			switch ke.Name {
			case "Z":
				if ke.Modifiers.Contain(key.ModShift) {
					ctrl.Redo()
				} else {
					ctrl.Undo()
				}
			case "Y":
				ctrl.Redo()
			case "C":
				return ActionCopy
			case "S":
				return ActionSave
			case "P":
				return ActionPin
			case ",":
				ctrl.StepFontSize(-1)
			case ".":
				ctrl.StepFontSize(1)
			}
			continue
		}
		switch ke.Name {
		case key.NameEscape:
			if tb != nil && tb.ClosePopover() {
				continue
			}
			if !ctrl.Escape() {
				return ActionCancel
			}
		case key.NameReturn, key.NameEnter:
			return ActionCommit
		case key.NameDeleteBackward, key.NameDeleteForward:
			ctrl.Delete()
		default:
			for _, t := range tools {
				if string(ke.Name) == t.key {
					ctrl.SetTool(t.tool)
				}
			}
		}
	}
}

// TextInput is the live text box shown while a text annotation is edited.
type TextInput struct {
	ed     widget.Editor
	target *TextEdit
}

// Update syncs the input with the controller's text edit; when editing
// ends, focus returns to fallback.
func (in *TextInput) Update(gtx layout.Context, ctrl *Controller, fallback event.Tag) {
	in.ed.Submit = true
	t := ctrl.Text()
	if t != in.target {
		in.target = t
		if t != nil {
			in.ed.SetText(t.Text)
			n := len([]rune(t.Text))
			in.ed.SetCaret(n, n)
		}
	}
	// Keep keyboard focus on the text box while editing and on fallback
	// otherwise, whatever was clicked in between.
	want := fallback
	if t != nil {
		want = &in.ed
	}
	if !gtx.Focused(want) {
		gtx.Execute(key.FocusCmd{Tag: want})
	}
	if t == nil {
		return
	}
	for {
		ev, ok := in.ed.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			ctrl.SetText(in.ed.Text())
		case widget.SubmitEvent:
			ctrl.CommitText()
			return
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &in.ed, Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			ctrl.CommitText()
			return
		}
	}
}

// Layout draws the text box over the canvas, styled like the rendered
// annotation.
func (in *TextInput) Layout(gtx layout.Context, th *material.Theme, ctrl *Controller, v Viewport) {
	t := ctrl.Text()
	if t == nil {
		return
	}
	measure := t.Text
	if measure == "" {
		measure = "M"
	}
	l, err := annotate.LayoutText(measure, t.Style.Width)
	if err != nil {
		slog.Error("measure text", "err", err)
		return
	}
	s := v.Scale
	pos := v.ToScreen(t.Pos)
	pad := l.Padding * s
	box := image.Rect(int(pos.X), int(pos.Y),
		int(pos.X+(l.Width+2*l.Padding)*s)+gtx.Dp(4), int(pos.Y+(l.Height()+2*l.Padding)*s))
	fg := t.Style.Color
	if t.Style.HasFill() {
		ui.FillRRect(gtx.Ops, box, int(pad), t.Style.Fill)
	}
	ui.StrokeRect(gtx.Ops, box.Inset(-gtx.Dp(2)), max(1, gtx.Dp(1)), ui.Accent)

	st := op.Offset(image.Pt(int(pos.X+pad), int(pos.Y+pad))).Push(gtx.Ops)
	defer st.Pop()
	ed := material.Editor(th, &in.ed, "")
	ed.Color = fg
	ed.SelectionColor = color.NRGBA{R: 0x3d, G: 0x8b, B: 0xff, A: 0x60}
	ed.Font.Weight = font.Bold
	ed.TextSize = unit.Sp(float32(t.Style.Width*s) / gtx.Metric.PxPerSp)
	egtx := gtx
	egtx.Constraints = layout.Constraints{Min: image.Pt(gtx.Dp(4), 0), Max: gtx.Constraints.Max}
	ed.Layout(egtx)
}
