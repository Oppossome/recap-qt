// Package editor is the annotation toolkit used by the capture overlay: a
// UI-independent tool controller plus the Gio toolbar, text input and
// selection drawing built on it.
package editor

import (
	"image/color"

	"github.com/Oppossome/recap-qt/internal/annotate"
)

// Tool is an editor tool.
type Tool int

// Editor tools.
const (
	ToolSelect Tool = iota
	ToolRect
	ToolEllipse
	ToolLine
	ToolArrow
	ToolPen
	ToolHighlighter
	ToolText
	ToolCounter
	ToolBlur
	ToolPixelate
)

// shapeKind is the kind of shape a drawing tool creates.
var shapeKind = map[Tool]annotate.Kind{
	ToolRect: annotate.KindRect, ToolEllipse: annotate.KindEllipse,
	ToolLine: annotate.KindLine, ToolArrow: annotate.KindArrow,
	ToolPen: annotate.KindPen, ToolHighlighter: annotate.KindHighlighter,
	ToolBlur: annotate.KindBlur, ToolPixelate: annotate.KindPixelate,
}

// Widths are the stroke width presets, in image pixels.
var Widths = []float64{3, 6, 10}

// FontSizes are the text size presets, in image pixels.
var FontSizes = []float64{12, 14, 16, 20, 24, 32, 40, 48, 64, 96}

const defaultFontSize = 24

// Palette is the quick colour swatches.
var Palette = []color.NRGBA{
	{R: 0xff, G: 0x3b, B: 0x30, A: 0xff}, // red
	{R: 0xff, G: 0x95, B: 0x00, A: 0xff}, // orange
	{R: 0xff, G: 0xd6, B: 0x0a, A: 0xff}, // yellow
	{R: 0x34, G: 0xc7, B: 0x59, A: 0xff}, // green
	{R: 0x0a, G: 0x84, B: 0xff, A: 0xff}, // blue
	{R: 0xbf, G: 0x5a, B: 0xf2, A: 0xff}, // purple
	{R: 0xff, G: 0xff, B: 0xff, A: 0xff}, // white
	{R: 0x1c, G: 0x1c, B: 0x1e, A: 0xff}, // black
}

// NoFill is the background colour meaning "no fill".
var NoFill = color.NRGBA{}

// minShapeSize is the smallest drag (image pixels) that creates a box or line.
const minShapeSize = 3

type dragMode int

const (
	dragNone dragMode = iota
	dragCreate
	dragMove
	dragHandle
)

// TextEdit is an in-progress text annotation.
type TextEdit struct {
	// Index of the text shape being edited, or -1 for a new one.
	Index int
	Pos   annotate.Point
	Text  string
	Style annotate.Style
}

// Controller holds editor state and turns pointer/keyboard input (in image
// pixels) into document changes.
type Controller struct {
	hist     *annotate.History
	tool     Tool
	fg, bg   color.NRGBA
	width    float64
	fontSize float64
	tol      float64

	// A style gesture (dragging through the colour picker) collapses all its
	// restyles into one undo step.
	gesture, gestureApplied bool

	selected int
	drag     dragMode
	start    annotate.Point
	orig     annotate.Shape
	handle   int
	draft    annotate.Shape
	text     *TextEdit
	revision int // bumps when the preview changes without a history change
}

// NewController creates a controller with an empty document.
func NewController() *Controller {
	return &Controller{
		hist:     annotate.NewHistory(),
		tool:     ToolArrow,
		fg:       Palette[0],
		bg:       NoFill,
		width:    Widths[1],
		fontSize: defaultFontSize,
		tol:      4,
		selected: -1,
	}
}

// History exposes the document history.
func (c *Controller) History() *annotate.History { return c.hist }

// Tool returns the active tool.
func (c *Controller) Tool() Tool { return c.tool }

// Selected returns the selected shape index or -1.
func (c *Controller) Selected() int { return c.selected }

// Text returns the in-progress text edit, if any.
func (c *Controller) Text() *TextEdit { return c.text }

// Dragging reports whether a pointer drag is in progress.
func (c *Controller) Dragging() bool { return c.drag != dragNone }

// SetTolerance sets the hit-test tolerance in image pixels.
func (c *Controller) SetTolerance(tol float64) { c.tol = tol }

// Revision changes whenever the preview may have changed.
func (c *Controller) Revision() int { return c.hist.Version()*1_000_000 + c.revision }

func (c *Controller) touch() { c.revision++ }

// SetTool switches tools, committing any text being edited.
func (c *Controller) SetTool(t Tool) {
	c.finishText()
	c.cancelDrag()
	c.tool = t
	c.touch()
}

// toolKind is the shape kind a tool creates, or "" for the select tool.
func toolKind(t Tool) annotate.Kind {
	switch t {
	case ToolText:
		return annotate.KindText
	case ToolCounter:
		return annotate.KindCounter
	default:
		return shapeKind[t]
	}
}

// selectedShape returns the selected shape from the current document.
func (c *Controller) selectedShape() (annotate.Shape, bool) {
	if c.selected < 0 {
		return nil, false
	}
	return c.hist.Current().Shapes[c.selected], true
}

// style returns the style for a new shape of the given kind.
func (c *Controller) style(kind annotate.Kind) annotate.Style {
	s := annotate.Style{Color: c.fg, Width: c.width}
	if annotate.SupportsFill(kind) {
		s.Fill = c.bg
	}
	switch kind {
	case annotate.KindText:
		s.Width = c.fontSize
	case annotate.KindHighlighter:
		s.Color.A = 0xff
		if c.fg == Palette[0] { // default red is a poor highlighter
			s.Color = Palette[2]
		}
	}
	return s
}

// Foreground is the colour of the edited or selected shape, or the colour
// for new shapes.
func (c *Controller) Foreground() color.NRGBA {
	if c.text != nil {
		return c.text.Style.Color
	}
	if s, ok := c.selectedShape(); ok {
		return s.Style().Color
	}
	return c.fg
}

// Background is the fill of the edited or selected shape, or the fill for
// new shapes. NoFill means none.
func (c *Controller) Background() color.NRGBA {
	if c.text != nil {
		return c.text.Style.Fill
	}
	if s, ok := c.selectedShape(); ok && annotate.SupportsFill(s.Kind()) {
		return s.Style().Fill
	}
	return c.bg
}

// Width is the stroke width of the selected shape, or the width for new
// shapes.
func (c *Controller) Width() float64 {
	if s, ok := c.selectedShape(); ok && s.Kind() != annotate.KindText && c.text == nil {
		return s.Style().Width
	}
	return c.width
}

// FontSize is the size of the edited or selected text, or the size for new
// text.
func (c *Controller) FontSize() float64 {
	if c.text != nil {
		return c.text.Style.Width
	}
	if t, ok := c.selectedText(); ok {
		return t.S.Width
	}
	return c.fontSize
}

// FillApplies reports whether a background colour is meaningful for the
// current tool, selection or text edit.
func (c *Controller) FillApplies() bool {
	if c.text != nil || annotate.SupportsFill(toolKind(c.tool)) {
		return true
	}
	s, ok := c.selectedShape()
	return ok && annotate.SupportsFill(s.Kind())
}

// activeKind is the kind the style controls act on: the edited text, the
// selected shape, or what the current tool creates ("" for the hand tool
// with nothing selected).
func (c *Controller) activeKind() annotate.Kind {
	if c.text != nil {
		return annotate.KindText
	}
	if s, ok := c.selectedShape(); ok {
		return s.Kind()
	}
	return toolKind(c.tool)
}

// ColorApplies reports whether the colour controls affect anything: the
// edited or selected shape, or shapes the current tool creates. Redactions
// (blur, pixelate) have no colour.
func (c *Controller) ColorApplies() bool {
	switch c.activeKind() {
	case "", annotate.KindBlur, annotate.KindPixelate:
		return false
	default:
		return true
	}
}

// WidthApplies reports whether the stroke width controls affect anything.
// Text is sized by its font size instead.
func (c *Controller) WidthApplies() bool {
	return c.ColorApplies() && c.activeKind() != annotate.KindText
}

// SetForeground changes the foreground colour for new shapes and recolours
// the edited or selected shape.
func (c *Controller) SetForeground(col color.NRGBA) {
	c.fg = col
	if c.text != nil {
		c.text.Style.Color = col
		c.touch()
		return
	}
	c.restyleSelected(func(s annotate.Style) annotate.Style { s.Color = col; return s })
}

// SetBackground changes the fill for new shapes and refills the edited or
// selected shape when it supports a fill.
func (c *Controller) SetBackground(col color.NRGBA) {
	c.bg = col
	if c.text != nil {
		c.text.Style.Fill = col
		c.touch()
		return
	}
	if s, ok := c.selectedShape(); ok && annotate.SupportsFill(s.Kind()) {
		c.restyleSelected(func(s annotate.Style) annotate.Style { s.Fill = col; return s })
	}
}

// SetWidth changes the stroke width and resizes the selected shape (text
// has its own font size).
func (c *Controller) SetWidth(w float64) {
	c.width = w
	if s, ok := c.selectedShape(); ok && s.Kind() != annotate.KindText && c.text == nil {
		c.restyleSelected(func(s annotate.Style) annotate.Style { s.Width = w; return s })
	}
}

// SetFontSize changes the font size for new text and the edited or selected
// text.
func (c *Controller) SetFontSize(size float64) {
	c.fontSize = size
	if c.text != nil {
		c.text.Style.Width = size
		c.touch()
		return
	}
	if _, ok := c.selectedText(); ok {
		c.restyleSelected(func(s annotate.Style) annotate.Style { s.Width = size; return s })
	}
}

// StepFontSize moves to the next larger (dir > 0) or smaller preset.
func (c *Controller) StepFontSize(dir int) {
	cur := c.FontSize()
	if dir > 0 {
		for _, s := range FontSizes {
			if s > cur {
				c.SetFontSize(s)
				return
			}
		}
		return
	}
	for i := len(FontSizes) - 1; i >= 0; i-- {
		if FontSizes[i] < cur {
			c.SetFontSize(FontSizes[i])
			return
		}
	}
}

// BeginStyleGesture starts a continuous style change (e.g. dragging in the
// colour picker): until EndStyleGesture, restyles form one undo step.
func (c *Controller) BeginStyleGesture() { c.gesture, c.gestureApplied = true, false }

// EndStyleGesture ends a continuous style change.
func (c *Controller) EndStyleGesture() { c.gesture, c.gestureApplied = false, false }

func (c *Controller) restyleSelected(f func(annotate.Style) annotate.Style) {
	shape, ok := c.selectedShape()
	if !ok {
		return
	}
	next := f(shape.Style())
	if next == shape.Style() {
		return
	}
	st := c.hist.Current().WithReplaced(c.selected, shape.WithStyle(next))
	if c.gesture && c.gestureApplied {
		c.hist.Amend(st)
		return
	}
	c.hist.Apply(st)
	c.gestureApplied = c.gesture
}

// Press starts an interaction at p.
func (c *Controller) Press(p annotate.Point) {
	c.finishText()
	c.cancelDrag()
	c.start = p
	cur := c.hist.Current()

	if i, ok := c.shapeHandleAt(p); ok {
		c.drag, c.orig, c.handle = dragHandle, cur.Shapes[c.selected], i
		return
	}

	switch c.tool {
	case ToolSelect:
		c.selected = cur.HitTest(p, c.tol)
		if c.selected >= 0 {
			c.drag, c.orig = dragMove, cur.Shapes[c.selected]
		}
	case ToolText:
		if i := cur.HitTest(p, c.tol); i >= 0 && cur.Shapes[i].Kind() == annotate.KindText {
			c.EditText(i)
			return
		}
		st := c.style(annotate.KindText)
		pad := st.Width * 0.3
		c.text = &TextEdit{Index: -1, Pos: p.Sub(annotate.Pt(pad, pad+st.Width*0.6)), Style: st}
		c.selected = -1
	case ToolCounter:
		counter := annotate.Counter{Center: p, N: annotate.NextCounter(cur.Shapes), S: c.style(annotate.KindCounter)}
		c.hist.Apply(cur.WithShape(counter))
		c.selected = len(c.hist.Current().Shapes) - 1
		c.drag, c.orig = dragMove, counter
	default:
		c.drag = dragCreate
		c.draft = c.newShape(p, p, false)
		c.selected = -1
	}
	c.touch()
}

func (c *Controller) newShape(a, b annotate.Point, shift bool) annotate.Shape {
	kind := shapeKind[c.tool]
	st := c.style(kind)
	switch kind {
	case annotate.KindLine, annotate.KindArrow:
		if shift {
			b = annotate.SnapAngle(a, b)
		}
		return annotate.Segment{K: kind, A: a, B: b, S: st}
	case annotate.KindPen, annotate.KindHighlighter:
		return annotate.Stroke{K: kind, Points: []annotate.Point{a}, S: st}
	default:
		if shift {
			b = annotate.SnapSquare(a, b)
		}
		return annotate.Box{K: kind, R: annotate.RectFromPoints(a, b), S: st}
	}
}

// Drag updates the interaction; shift constrains shapes.
func (c *Controller) Drag(p annotate.Point, shift bool) {
	switch c.drag {
	case dragCreate:
		if stroke, ok := c.draft.(annotate.Stroke); ok {
			last := stroke.Points[len(stroke.Points)-1]
			if p.Sub(last).Len() >= 1 {
				pts := make([]annotate.Point, len(stroke.Points), len(stroke.Points)+1)
				copy(pts, stroke.Points)
				stroke.Points = append(pts, p)
				c.draft = stroke
			}
		} else {
			c.draft = c.newShape(c.start, p, shift)
		}
	case dragMove:
		c.draft = c.orig.Translate(p.Sub(c.start))
	case dragHandle:
		if seg, ok := c.orig.(annotate.Segment); ok && shift {
			anchor := seg.B
			if c.handle == 1 {
				anchor = seg.A
			}
			p = annotate.SnapAngle(anchor, p)
		}
		c.draft = c.orig.WithHandle(c.handle, p)
	default:
		return
	}
	c.touch()
}

// Release finishes the interaction.
func (c *Controller) Release(p annotate.Point, shift bool) {
	c.Drag(p, shift)
	cur := c.hist.Current()
	switch c.drag {
	case dragCreate:
		if c.draft != nil && bigEnough(c.draft) {
			c.hist.Apply(cur.WithShape(c.draft))
			c.selected = len(c.hist.Current().Shapes) - 1
		}
	case dragMove, dragHandle:
		if c.draft != nil && c.selected >= 0 && p != c.start {
			c.hist.Apply(cur.WithReplaced(c.selected, c.draft))
		}
	}
	c.cancelDrag()
	c.touch()
}

func bigEnough(s annotate.Shape) bool {
	switch v := s.(type) {
	case annotate.Box:
		return v.R.Dx() >= minShapeSize && v.R.Dy() >= minShapeSize
	case annotate.Segment:
		return v.B.Sub(v.A).Len() >= minShapeSize
	default:
		return true // a single pen click draws a dot
	}
}

// shapeHandleAt returns the handle of the selected shape under p.
func (c *Controller) shapeHandleAt(p annotate.Point) (int, bool) {
	if c.selected < 0 || c.text != nil {
		return 0, false
	}
	for i, h := range c.hist.Current().Shapes[c.selected].Handles() {
		if p.Sub(h).Len() <= c.tol*1.5 {
			return i, true
		}
	}
	return 0, false
}

// OnShapeHandle reports whether p is on a handle of the selected shape, so
// the overlay can let shape handles take priority over selection handles.
func (c *Controller) OnShapeHandle(p annotate.Point) bool {
	_, ok := c.shapeHandleAt(p)
	return ok
}

func (c *Controller) cancelDrag() {
	c.drag, c.draft, c.orig = dragNone, nil, nil
}

// DoubleClick edits the text shape at p.
func (c *Controller) DoubleClick(p annotate.Point) {
	if i := c.hist.Current().HitTest(p, c.tol); i >= 0 && c.hist.Current().Shapes[i].Kind() == annotate.KindText {
		c.cancelDrag()
		c.EditText(i)
	}
}

// EditText starts editing the existing text shape i.
func (c *Controller) EditText(i int) {
	t, ok := c.hist.Current().Shapes[i].(annotate.Text)
	if !ok {
		return
	}
	c.selected = i
	c.text = &TextEdit{Index: i, Pos: t.Pos, Text: t.Text, Style: t.S}
	c.touch()
}

// SetText updates the in-progress text.
func (c *Controller) SetText(s string) {
	if c.text != nil && c.text.Text != s {
		c.text.Text = s
		c.touch()
	}
}

// finishText commits the in-progress text; empty text deletes it.
func (c *Controller) finishText() {
	t := c.text
	if t == nil {
		return
	}
	c.text = nil
	cur := c.hist.Current()
	shape := annotate.Text{Pos: t.Pos, Text: t.Text, S: t.Style}
	switch {
	case t.Index >= 0 && t.Text == "":
		c.hist.Apply(cur.WithoutShape(t.Index))
		c.selected = -1
	case t.Index >= 0:
		if old := cur.Shapes[t.Index].(annotate.Text); old != shape {
			c.hist.Apply(cur.WithReplaced(t.Index, shape))
		}
		c.selected = t.Index
	case t.Text != "":
		c.hist.Apply(cur.WithShape(shape))
		c.selected = len(c.hist.Current().Shapes) - 1
	}
	c.touch()
}

// CommitText finishes text editing.
func (c *Controller) CommitText() { c.finishText() }

// Escape commits text, cancels a drag, or clears the selection, in that
// order of priority. It reports whether it did anything.
func (c *Controller) Escape() bool {
	switch {
	case c.text != nil:
		c.finishText()
	case c.drag != dragNone:
		c.cancelDrag()
	case c.selected >= 0:
		c.selected = -1
	default:
		return false
	}
	c.touch()
	return true
}

// Delete removes the selected shape.
func (c *Controller) Delete() {
	if c.text != nil || c.selected < 0 {
		return
	}
	c.hist.Apply(c.hist.Current().WithoutShape(c.selected))
	c.selected = -1
}

// Undo reverts the last change.
func (c *Controller) Undo() {
	c.finishText()
	c.cancelDrag()
	c.hist.Undo()
	c.selected = -1
}

// Redo re-applies the last undone change.
func (c *Controller) Redo() {
	c.finishText()
	c.cancelDrag()
	c.hist.Redo()
	c.selected = -1
}

// Preview is the state to display: the document plus any in-progress
// change. hide lists shapes not to draw (text being edited is drawn by the
// text input instead).
func (c *Controller) Preview() (st annotate.State, hide map[int]bool) {
	st = c.hist.Current()
	switch c.drag {
	case dragCreate:
		if c.draft != nil {
			st = st.WithShape(c.draft)
		}
	case dragMove, dragHandle:
		if c.draft != nil && c.selected >= 0 {
			st = st.WithReplaced(c.selected, c.draft)
		}
	}
	if c.text != nil && c.text.Index >= 0 {
		hide = map[int]bool{c.text.Index: true}
	}
	return st, hide
}

// SelectedShape returns the selected shape as currently previewed.
func (c *Controller) SelectedShape() (annotate.Shape, bool) {
	if c.selected < 0 || c.text != nil {
		return nil, false
	}
	st, _ := c.Preview()
	if c.selected >= len(st.Shapes) {
		return nil, false
	}
	return st.Shapes[c.selected], true
}

// selectedText returns the selected shape if it is text.
func (c *Controller) selectedText() (annotate.Text, bool) {
	if c.selected < 0 {
		return annotate.Text{}, false
	}
	t, ok := c.hist.Current().Shapes[c.selected].(annotate.Text)
	return t, ok
}

// TextOptionsVisible reports whether text options (the background toggle)
// apply: the text tool is active, or text is being edited or selected.
func (c *Controller) TextOptionsVisible() bool {
	_, selected := c.selectedText()
	return c.tool == ToolText || c.text != nil || selected
}

// ShapeAt reports whether a shape lies under p (with the hit tolerance).
func (c *Controller) ShapeAt(p annotate.Point) bool {
	return c.hist.Current().HitTest(p, c.tol) >= 0
}
