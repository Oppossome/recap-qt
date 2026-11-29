package editor

import (
	"image"
	"log/slog"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/annotate"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

// PaintShapeSelection outlines the selected shape and draws its handles.
func PaintShapeSelection(p *qt.QPainter, ctrl *Controller, v Viewport) {
	shape, ok := ctrl.SelectedShape()
	if !ok {
		return
	}
	r := v.RectToScreen(shape.Bounds()).Inset(-3)
	ui.StrokeRect(p, r, 1, ui.Colors().Accent)
	for _, h := range shape.Handles() {
		PaintHandle(p, v.ToScreen(h))
	}
}

// PaintHandle draws a square drag handle centred on c (window pixels).
func PaintHandle(p *qt.QPainter, c annotate.Point) {
	const hs = 5
	box := image.Rect(int(c.X)-hs, int(c.Y)-hs, int(c.X)+hs, int(c.Y)+hs)
	ui.FillRect(p, box, ui.Colors().Accent)
	ui.FillRect(p, box.Inset(2), ui.White)
}

// PaintTextBox draws the background and outline of the text annotation
// being edited; the TextInput sits on top.
func PaintTextBox(p *qt.QPainter, ctrl *Controller, v Viewport) {
	t := ctrl.Text()
	if t == nil {
		return
	}
	box, pad, ok := textBox(t, v)
	if !ok {
		return
	}
	if t.Style.HasFill() {
		ui.FillRRect(p, box, int(pad), t.Style.Fill)
	}
	ui.StrokeRect(p, box.Inset(-2), 1, ui.Colors().Accent)
}

// TextInput is the live text box shown while a text annotation is
// edited: a frameless line edit placed over the canvas widget.
type TextInput struct {
	edit   *qt.QLineEdit
	ctrl   *Controller
	target *TextEdit
	px     int
	// onChange runs after the text changed or editing ended, so the host
	// can repaint and take focus back.
	onChange func()
}

// NewTextInput adds a hidden text field to host (the canvas).
func NewTextInput(host *qt.QWidget, ctrl *Controller, onChange func()) *TextInput {
	in := &TextInput{edit: qt.NewQLineEdit(host), ctrl: ctrl, onChange: onChange}
	in.edit.SetFrame(false)
	in.edit.SetVisible(false)
	in.edit.OnTextEdited(func(s string) {
		if in.ctrl.Text() == nil {
			return
		}
		in.ctrl.SetText(s)
		in.onChange()
	})
	in.edit.OnReturnPressed(in.Commit)
	return in
}

// Commit finishes the text being edited.
func (in *TextInput) Commit() {
	if in.ctrl.Text() == nil {
		return
	}
	in.ctrl.CommitText()
	in.onChange()
}

// Editing reports whether the text field is showing.
func (in *TextInput) Editing() bool { return in.target != nil }

// HasFocus reports whether the field has the keyboard focus.
func (in *TextInput) HasFocus() bool { return in.edit.HasFocus() }

// Sync shows, moves and styles the field to match the controller's text
// edit, or hides it when no text is being edited.
func (in *TextInput) Sync(v Viewport) {
	t := in.ctrl.Text()
	if t == nil {
		if in.target != nil {
			in.target = nil
			in.edit.SetVisible(false)
		}
		return
	}
	box, pad, ok := textBox(t, v)
	if !ok {
		return
	}
	px := textPx(t, v.Scale)
	if t != in.target || px != in.px {
		in.px = px
		in.edit.SetFont(ui.Font(px, true))
		c := t.Style.Color
		in.edit.SetStyleSheet("background: transparent; border: none; padding: 0; color: " + ui.CSS(c) + ";")
	}
	if t != in.target {
		in.target = t
		in.edit.SetText(t.Text)
		in.edit.SetVisible(true)
		in.edit.SetFocus()
		in.edit.End(false)
	}
	at := image.Pt(int(float64(box.Min.X)+pad), int(float64(box.Min.Y)+pad))
	w := max(box.Dx()+px*2, 60)
	in.edit.SetGeometry(at.X, at.Y, w, px+px/2)
}

// textBox is where the live text box sits over the canvas, in window
// pixels, and the padding inside it.
func textBox(t *TextEdit, v Viewport) (box image.Rectangle, pad float64, ok bool) {
	measure := t.Text
	if measure == "" {
		measure = "M"
	}
	l, err := annotate.LayoutText(measure, t.Style.Width)
	if err != nil {
		slog.Error("measure text", "err", err)
		return image.Rectangle{}, 0, false
	}
	s := v.Scale
	pos := v.ToScreen(t.Pos)
	pad = l.Padding * s
	box = image.Rect(int(pos.X), int(pos.Y),
		int(pos.X+(l.Width+2*l.Padding)*s)+4, int(pos.Y+(l.Height()+2*l.Padding)*s))
	return box, pad, true
}

// textPx is the edited text's size on screen in pixels.
func textPx(t *TextEdit, scale float64) int { return max(1, int(t.Style.Width*scale+0.5)) }
