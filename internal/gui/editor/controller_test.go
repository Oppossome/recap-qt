package editor

import (
	"testing"

	"github.com/Oppossome/recap-qt/internal/annotate"
)

var pt = annotate.Pt

func newTestController() *Controller {
	return NewController()
}

func shapes(c *Controller) []annotate.Shape { return c.History().Current().Shapes }

func TestDrawRectangleCreatesAndSelects(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolRect)
	c.Press(pt(10, 10))
	c.Drag(pt(50, 40), false)
	if st, _ := c.Preview(); len(st.Shapes) != 1 || len(shapes(c)) != 0 {
		t.Fatal("draft should be previewed but not committed while dragging")
	}
	c.Release(pt(60, 30), false)
	if len(shapes(c)) != 1 || c.Selected() != 0 {
		t.Fatalf("shapes=%d selected=%d", len(shapes(c)), c.Selected())
	}
	if got := shapes(c)[0].(annotate.Box).R; got != annotate.RectFromPoints(pt(10, 10), pt(60, 30)) {
		t.Fatalf("rect = %v", got)
	}
}

func TestTinyDragCreatesNothing(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolArrow)
	c.Press(pt(10, 10))
	c.Release(pt(11, 11), false)
	if len(shapes(c)) != 0 {
		t.Fatal("a click should not create an arrow")
	}
}

func TestShiftConstrains(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolEllipse)
	c.Press(pt(0, 0))
	c.Release(pt(40, 10), true)
	if r := shapes(c)[0].(annotate.Box).R; r.Dx() != r.Dy() {
		t.Fatalf("shift ellipse should be a circle: %v", r)
	}
}

func TestSelectMoveUndo(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolRect)
	c.Press(pt(10, 10))
	c.Release(pt(50, 50), false)

	c.SetTool(ToolSelect)
	c.Press(pt(30, 30))
	c.Drag(pt(40, 35), false)
	c.Release(pt(40, 35), false)
	if got := shapes(c)[0].(annotate.Box).R; got != annotate.RectFromPoints(pt(20, 15), pt(60, 55)) {
		t.Fatalf("moved rect = %v", got)
	}
	c.Undo()
	if got := shapes(c)[0].(annotate.Box).R; got != annotate.RectFromPoints(pt(10, 10), pt(50, 50)) {
		t.Fatalf("undo move = %v", got)
	}
	c.Redo()
	if got := shapes(c)[0].(annotate.Box).R.Min; got != pt(20, 15) {
		t.Fatalf("redo move = %v", got)
	}
}

func TestClickWithoutMoveDoesNotAddHistory(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolRect)
	c.Press(pt(10, 10))
	c.Release(pt(50, 50), false)
	v := c.History().Version()
	c.SetTool(ToolSelect)
	c.Press(pt(30, 30))
	c.Release(pt(30, 30), false)
	if c.History().Version() != v || c.Selected() != 0 {
		t.Fatalf("version %d->%d selected %d", v, c.History().Version(), c.Selected())
	}
}

func TestHandleResizeWorksWithAnyTool(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolRect)
	c.Press(pt(10, 10))
	c.Release(pt(50, 50), false) // selected, rect tool still active
	c.Press(pt(50, 50))          // bottom-right handle
	c.Release(pt(80, 90), false)
	if len(shapes(c)) != 1 {
		t.Fatalf("handle drag created a new shape: %d shapes", len(shapes(c)))
	}
	if got := shapes(c)[0].(annotate.Box).R; got != annotate.RectFromPoints(pt(10, 10), pt(80, 90)) {
		t.Fatalf("resized = %v", got)
	}
}

func TestPenRecordsPath(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolPen)
	c.Press(pt(0, 0))
	c.Drag(pt(0.2, 0), false) // below 1px threshold: ignored
	c.Drag(pt(5, 0), false)
	c.Drag(pt(10, 5), false)
	c.Release(pt(10, 5), false)
	if got := len(shapes(c)[0].(annotate.Stroke).Points); got != 3 {
		t.Fatalf("points = %d", got)
	}
}

func TestCountersIncrement(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolCounter)
	for i := range 3 {
		c.Press(pt(float64(100*i), 100))
		c.Release(pt(float64(100*i), 100), false)
	}
	for i, s := range shapes(c) {
		if s.(annotate.Counter).N != i+1 {
			t.Fatalf("counter %d has N=%d", i, s.(annotate.Counter).N)
		}
	}
}

func TestTextCreateEditDelete(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolText)
	c.Press(pt(100, 100))
	if c.Text() == nil || c.Text().Index != -1 {
		t.Fatal("text edit should start")
	}
	c.SetText("hello")
	c.Escape() // commits
	if len(shapes(c)) != 1 || shapes(c)[0].(annotate.Text).Text != "hello" {
		t.Fatalf("shapes = %v", shapes(c))
	}

	// Clicking existing text with the text tool edits it, hiding the shape.
	pos := shapes(c)[0].(annotate.Text).Pos
	c.Press(pos.Add(pt(5, 5)))
	if c.Text() == nil || c.Text().Index != 0 {
		t.Fatal("should edit existing text")
	}
	if _, hide := c.Preview(); !hide[0] {
		t.Fatal("edited text should be hidden from the render")
	}
	c.SetText("")
	c.CommitText()
	if len(shapes(c)) != 0 {
		t.Fatal("emptying text should delete it")
	}
	c.Press(pt(500, 500))
	c.CommitText() // empty new text: nothing created
	if len(shapes(c)) != 0 {
		t.Fatal("empty new text should not be created")
	}
}

func TestStyleChangesApplyToSelection(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolArrow)
	c.Press(pt(0, 0))
	c.Release(pt(100, 0), false)
	c.SetForeground(Palette[4])
	c.SetWidth(Widths[2])
	s := shapes(c)[0].Style()
	if s.Color != Palette[4] || s.Width != Widths[2] {
		t.Fatalf("style = %+v", s)
	}
	c.Undo()
	if shapes(c)[0].Style().Width != Widths[1] {
		t.Fatal("width change should be undoable")
	}
}

func TestDeleteAndEscape(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolLine)
	c.Press(pt(0, 0))
	c.Release(pt(50, 50), false)
	if !c.Escape() || c.Selected() != -1 {
		t.Fatal("escape should deselect")
	}
	if c.Escape() {
		t.Fatal("escape with nothing to do should report false")
	}
	c.SetTool(ToolSelect)
	c.Press(pt(25, 25))
	c.Release(pt(25, 25), false)
	c.Delete()
	if len(shapes(c)) != 0 {
		t.Fatal("delete failed")
	}
}

func TestDeleteSelectedWithSelectTool(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolRect)
	c.Press(pt(10, 10))
	c.Release(pt(60, 60), false)
	c.SetTool(ToolSelect)
	c.Press(pt(30, 30))
	c.Release(pt(30, 30), false)
	c.Delete()
	if len(shapes(c)) != 0 || c.Selected() != -1 {
		t.Fatalf("shapes=%d selected=%d", len(shapes(c)), c.Selected())
	}
}

func TestBackgroundAppliesToFillableShapesOnly(t *testing.T) {
	c := newTestController()
	if c.FillApplies() {
		t.Fatal("arrow tool has no fill")
	}
	c.SetTool(ToolRect)
	if !c.FillApplies() || c.Background() != NoFill {
		t.Fatal("rect tool supports fill; default is none")
	}
	c.SetBackground(Palette[4])
	c.Press(pt(10, 10))
	c.Release(pt(60, 60), false)
	if got := shapes(c)[0].Style().Fill; got != Palette[4] {
		t.Fatalf("new rect fill = %v", got)
	}

	// Restyling the selected rect is undoable.
	c.SetBackground(NoFill)
	if shapes(c)[0].Style().HasFill() {
		t.Fatal("fill not cleared on the selection")
	}
	c.Undo()
	if shapes(c)[0].Style().Fill != Palette[4] {
		t.Fatal("fill change should be undoable")
	}

	// Arrows ignore the background.
	c.SetTool(ToolArrow)
	c.Press(pt(0, 100))
	c.Release(pt(100, 100), false)
	v := c.History().Version()
	c.SetBackground(Palette[1])
	if c.History().Version() != v || shapes(c)[1].Style().HasFill() {
		t.Fatal("setting a background must not touch an arrow")
	}
}

func TestTextColoursAndFontSize(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolText)
	if !c.TextOptionsVisible() || c.FontSize() != defaultFontSize {
		t.Fatalf("font size = %v", c.FontSize())
	}
	c.Press(pt(100, 100))
	c.SetText("hi")
	c.SetForeground(Palette[6])
	c.SetBackground(Palette[7])
	c.StepFontSize(1)
	c.CommitText()
	txt := shapes(c)[0].(annotate.Text)
	if txt.S.Color != Palette[6] || txt.S.Fill != Palette[7] || txt.S.Width != 32 {
		t.Fatalf("text style = %+v", txt.S)
	}

	// Font size on the selected text, stepping down past the smallest preset.
	c.SetFontSize(FontSizes[0])
	if c.FontSize() != FontSizes[0] {
		t.Fatalf("selected text size = %v", c.FontSize())
	}
	c.StepFontSize(-1)
	if c.FontSize() != FontSizes[0] {
		t.Fatal("stepping below the smallest preset should do nothing")
	}
	// Stroke width does not change text.
	c.SetWidth(Widths[2])
	if shapes(c)[0].Style().Width != FontSizes[0] {
		t.Fatal("stroke width must not resize text")
	}
}

func TestStyleGestureIsOneUndoStep(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolRect)
	c.Press(pt(10, 10))
	c.Release(pt(60, 60), false)
	before := shapes(c)[0].Style().Color

	c.BeginStyleGesture()
	for i := range 5 {
		c.SetForeground(Palette[i+1])
	}
	c.EndStyleGesture()
	if shapes(c)[0].Style().Color != Palette[5] {
		t.Fatal("last gesture colour not applied")
	}
	c.Undo()
	if shapes(c)[0].Style().Color != before {
		t.Fatal("one undo should revert the whole gesture")
	}
}

func TestStyleControlsApply(t *testing.T) {
	cases := []struct {
		name         string
		setup        func(c *Controller)
		color, width bool
	}{
		{"hand with nothing selected", func(c *Controller) { c.SetTool(ToolSelect) }, false, false},
		{"hand with a rectangle selected", func(c *Controller) {
			c.SetTool(ToolRect)
			c.Press(pt(10, 10))
			c.Release(pt(50, 50), false)
			c.SetTool(ToolSelect)
			c.Press(pt(10, 30)) // on the outline
			c.Release(pt(10, 30), false)
		}, true, true},
		{"pen", func(c *Controller) { c.SetTool(ToolPen) }, true, true},
		{"counter", func(c *Controller) { c.SetTool(ToolCounter) }, true, true},
		{"text", func(c *Controller) { c.SetTool(ToolText) }, true, false},
		{"blur", func(c *Controller) { c.SetTool(ToolBlur) }, false, false},
		{"pixelate", func(c *Controller) { c.SetTool(ToolPixelate) }, false, false},
	}
	for _, tc := range cases {
		c := newTestController()
		c.SetTolerance(4)
		tc.setup(c)
		if got := c.ColorApplies(); got != tc.color {
			t.Errorf("%s: ColorApplies = %v, want %v", tc.name, got, tc.color)
		}
		if got := c.WidthApplies(); got != tc.width {
			t.Errorf("%s: WidthApplies = %v, want %v", tc.name, got, tc.width)
		}
	}
}
