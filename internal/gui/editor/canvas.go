package editor

import (
	"image"
	"image/color"
	"log/slog"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"

	"github.com/Oppossome/goshot/internal/annotate"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

// DrawShapeSelection outlines the selected shape and draws its handles.
func DrawShapeSelection(cr *cairo.Context, ctrl *Controller, v Viewport) {
	shape, ok := ctrl.SelectedShape()
	if !ok {
		return
	}
	r := v.RectToScreen(shape.Bounds()).Inset(-3)
	ui.StrokeRect(cr, r, 1, ui.Colors().Accent)
	for _, h := range shape.Handles() {
		DrawHandle(cr, v.ToScreen(h))
	}
}

// DrawHandle draws a square drag handle centred on c (window pixels).
func DrawHandle(cr *cairo.Context, c annotate.Point) {
	const hs = 5
	box := image.Rect(int(c.X)-hs, int(c.Y)-hs, int(c.X)+hs, int(c.Y)+hs)
	ui.FillRect(cr, box, ui.Colors().Accent)
	ui.FillRect(cr, box.Inset(2), ui.White)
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

// DrawTextBox draws the background and outline of the text annotation
// being edited; the TextInput widget sits on top.
func DrawTextBox(cr *cairo.Context, ctrl *Controller, v Viewport) {
	t := ctrl.Text()
	if t == nil {
		return
	}
	box, pad, ok := textBox(t, v)
	if !ok {
		return
	}
	if t.Style.HasFill() {
		ui.FillRRect(cr, box, int(pad), t.Style.Fill)
	}
	ui.StrokeRect(cr, box.Inset(-2), 1, ui.Colors().Accent)
}

// TextInput is the live text box shown while a text annotation is edited.
// It is an overlay child of the gtk.Overlay that holds the canvas.
type TextInput struct {
	entry  *gtk.Text
	ctrl   *Controller
	target *TextEdit
	// at is where the field goes, in canvas pixels; the host positions it
	// there (see Widget and Position).
	at image.Point
	// style is the styling last applied; reapplying it would make GTK
	// re-measure the field on every sync.
	style textStyle
	// onChange runs after the text changed or editing ended, so the host
	// can redraw and move focus.
	onChange func()
}

// NewTextInput adds a hidden text field to host, whose main child is the
// canvas. onChange runs on every edit and when editing ends.
func NewTextInput(host *gtk.Overlay, ctrl *Controller, onChange func()) *TextInput {
	in := &TextInput{entry: gtk.NewText(), ctrl: ctrl, onChange: onChange}
	in.entry.SetVisible(false)
	in.entry.SetPropagateTextWidth(true)
	in.entry.ConnectChanged(func() {
		// SetText ignores unchanged text, so Sync loading the text is a no-op.
		if in.ctrl.Text() == nil {
			return
		}
		in.ctrl.SetText(in.entry.Text())
		in.onChange()
	})
	in.entry.ConnectActivate(in.commit)
	ui.OnKey(&in.entry.Widget, true, func(k ui.Key) bool {
		if k.Val != gdk.KEY_Escape {
			return false
		}
		in.commit()
		return true
	})
	host.AddOverlay(in.entry)
	return in
}

func (in *TextInput) commit() {
	if in.ctrl.Text() == nil {
		return
	}
	in.ctrl.CommitText()
	in.onChange()
}

// Widget is the text field, for the host overlay to recognise.
func (in *TextInput) Widget() *gtk.Text { return in.entry }

// Position is the field's allocation in the host: at its natural size,
// with its top-left corner over the edited text. It is empty, without
// measuring, while no text is edited.
func (in *TextInput) Position() image.Rectangle {
	if !in.Editing() {
		return image.Rectangle{}
	}
	_, w, _, _ := in.entry.Measure(gtk.OrientationHorizontal, -1)
	_, h, _, _ := in.entry.Measure(gtk.OrientationVertical, w)
	return image.Rectangle{Min: in.at, Max: in.at.Add(image.Pt(w, h))}
}

// Editing reports whether the text field is showing.
func (in *TextInput) Editing() bool { return in.target != nil }

// Sync shows, moves and styles the field to match the controller's text
// edit, or hides it when no text is being edited.
func (in *TextInput) Sync(v Viewport) {
	t := in.ctrl.Text()
	if t == nil {
		in.target = nil
		in.entry.SetVisible(false)
		return
	}
	box, pad, ok := textBox(t, v)
	if !ok {
		return
	}
	if t != in.target {
		in.target = t
		in.entry.SetText(t.Text)
		in.entry.SetVisible(true)
		in.entry.GrabFocus()
		in.entry.SetPosition(-1)
	}
	in.at = image.Pt(int(float64(box.Min.X)+pad), int(float64(box.Min.Y)+pad))
	if style := (textStyle{t.Style.Color, textPx(t, v.Scale)}); style != in.style {
		in.style = style
		in.entry.SetAttributes(textAttrs(style))
	}
}

// textStyle is how the text field looks: the annotation's colour and its
// size on screen in pixels.
type textStyle struct {
	color color.NRGBA
	px    int
}

func textPx(t *TextEdit, scale float64) int { return max(1, int(t.Style.Width*scale+0.5)) }

// textAttrs styles the field like the rendered annotation: bold, in the
// annotation's colour and size on screen.
func textAttrs(s textStyle) *pango.AttrList {
	c := s.color
	attrs := pango.NewAttrList()
	attrs.Insert(pango.NewAttrWeight(pango.WeightBold))
	attrs.Insert(pango.NewAttrForeground(uint16(c.R)*257, uint16(c.G)*257, uint16(c.B)*257))
	attrs.Insert(pango.NewAttrForegroundAlpha(uint16(c.A) * 257))
	attrs.Insert(pango.NewAttrSizeAbsolute(s.px * pango.SCALE))
	return attrs
}
