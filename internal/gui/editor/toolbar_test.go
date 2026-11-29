package editor

import (
	"image"
	"testing"
	"time"

	"gioui.org/io/event"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/unit"
)

func TestPlacePopover(t *testing.T) {
	win := image.Pt(1920, 1080)
	size := image.Pt(240, 300)
	toolbar := image.Rect(400, 700, 1400, 750)
	anchor := image.Rect(820, 708, 864, 742)
	cases := []struct {
		name    string
		toolbar image.Rectangle
		anchor  image.Rectangle
		want    image.Point
	}{
		{"above the toolbar, aligned to the anchor", toolbar, anchor, image.Pt(820, 392)},
		{"below when no room above", image.Rect(400, 100, 1400, 150), image.Rect(820, 108, 864, 142), image.Pt(820, 158)},
		{"kept inside the right edge", toolbar, image.Rect(1850, 708, 1890, 742), image.Pt(1672, 392)},
	}
	for _, c := range cases {
		if got := placePopover(c.anchor, c.toolbar, size, win, 8); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSelectTargetTogglesPicker(t *testing.T) {
	var tb Toolbar
	tb.selectTarget(targetForeground) // already the target: opens the picker
	if tb.open != popoverPicker || tb.picker.target != targetForeground {
		t.Fatalf("open=%v target=%v", tb.open, tb.picker.target)
	}
	tb.selectTarget(targetBackground) // switching target retargets the open picker
	if tb.target != targetBackground || tb.picker.target != targetBackground || tb.open != popoverPicker {
		t.Fatalf("target=%v picker=%v open=%v", tb.target, tb.picker.target, tb.open)
	}
	tb.selectTarget(targetBackground) // same target again: closes
	if tb.PopoverOpen() {
		t.Fatal("picker should close")
	}
}

func TestBackgroundTargetFallsBackWhenFillDoesNotApply(t *testing.T) {
	var tb Toolbar
	tb.target = targetBackground
	tb.open, tb.picker.target = popoverPicker, targetBackground
	c := newTestController() // arrow tool: no fill
	tb.Update(layout.Context{}, c)
	if tb.target != targetForeground || tb.PopoverOpen() {
		t.Fatalf("target=%v open=%v", tb.target, tb.open)
	}
}

func TestSwatchesSetTheTargetedColour(t *testing.T) {
	var tb Toolbar
	c := newTestController()
	c.SetTool(ToolRect)
	tb.setTarget(c, Palette[3])
	tb.target = targetBackground
	tb.setTarget(c, Palette[4])
	if c.Foreground() != Palette[3] || c.Background() != Palette[4] {
		t.Fatalf("fg=%v bg=%v", c.Foreground(), c.Background())
	}
}

// keyFrames runs HandleKeys through a real input router.
func keyFrames(r *input.Router, tag event.Tag, c *Controller, tb *Toolbar, n int) Action {
	var act Action
	for range n {
		var ops op.Ops
		gtx := layout.Context{
			Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(100, 100)), Source: r.Source(),
		}
		area := clip.Rect(image.Rect(0, 0, 100, 100)).Push(gtx.Ops)
		event.Op(gtx.Ops, tag)
		area.Pop()
		act = HandleKeys(gtx, tag, c, tb)
		if !gtx.Focused(tag) {
			gtx.Execute(key.FocusCmd{Tag: tag})
		}
		r.Frame(&ops)
	}
	return act
}

func TestEscapeClosesPopoverBeforeCancelling(t *testing.T) {
	var (
		r   input.Router
		tb  Toolbar
		tag = new(int)
	)
	c := newTestController()
	keyFrames(&r, tag, c, &tb, 3)
	tb.open = popoverSizes

	r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	if act := keyFrames(&r, tag, c, &tb, 1); act != ActionNone || tb.PopoverOpen() {
		t.Fatalf("first Esc: action %v, popover open %v", act, tb.PopoverOpen())
	}
	r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	if act := keyFrames(&r, tag, c, &tb, 1); act != ActionCancel {
		t.Fatalf("second Esc: action %v, want cancel", act)
	}
}

func TestFontSizeShortcuts(t *testing.T) {
	var (
		r   input.Router
		tb  Toolbar
		tag = new(int)
	)
	c := newTestController()
	c.SetTool(ToolText)
	keyFrames(&r, tag, c, &tb, 3)
	r.Queue(key.Event{Name: ".", Modifiers: key.ModShortcut | key.ModShift, State: key.Press})
	keyFrames(&r, tag, c, &tb, 1)
	if c.FontSize() != 32 {
		t.Fatalf("font size = %v, want 32", c.FontSize())
	}
	r.Queue(key.Event{Name: ",", Modifiers: key.ModShortcut | key.ModShift, State: key.Press})
	keyFrames(&r, tag, c, &tb, 1)
	if c.FontSize() != 24 {
		t.Fatalf("font size = %v, want 24", c.FontSize())
	}
}

func TestColorPickerClosesWhenColourStopsApplying(t *testing.T) {
	var tb Toolbar
	c := newTestController()
	c.SetTool(ToolRect)
	tb.selectTarget(targetForeground)
	if !tb.PopoverOpen() {
		t.Fatal("picker should open")
	}
	c.SetTool(ToolBlur)
	tb.Update(layout.Context{}, c)
	if tb.PopoverOpen() {
		t.Fatal("picker should close for the blur tool")
	}
}

func TestToolbarHidesInapplicableControls(t *testing.T) {
	var tb Toolbar
	c := newTestController()
	c.SetTool(ToolPen)
	full := len(tb.toolGroup(c)) + len(tb.actionGroup(c))
	c.SetTool(ToolBlur)
	if got := len(tb.toolGroup(c)); got != len(tools) {
		t.Errorf("blur tool group has %d items, want only the %d tools", got, len(tools))
	}
	if got := len(tb.toolGroup(c)) + len(tb.actionGroup(c)); got >= full {
		t.Errorf("blur toolbar has %d items, want fewer than pen's %d", got, full)
	}
}
