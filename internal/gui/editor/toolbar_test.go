package editor

import (
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

func TestSelectTargetTogglesPicker(t *testing.T) {
	var s toolbarState
	s.selectTarget(targetForeground) // already the target: opens the picker
	if s.open != popoverPicker || s.pickerTarget != targetForeground {
		t.Fatalf("open=%v target=%v", s.open, s.pickerTarget)
	}
	s.selectTarget(targetBackground) // switching target retargets the open picker
	if s.target != targetBackground || s.pickerTarget != targetBackground || s.open != popoverPicker {
		t.Fatalf("target=%v picker=%v open=%v", s.target, s.pickerTarget, s.open)
	}
	s.selectTarget(targetBackground) // same target again: closes
	if s.open != popoverNone {
		t.Fatal("picker should close")
	}
}

func TestBackgroundTargetFallsBackWhenFillDoesNotApply(t *testing.T) {
	s := toolbarState{target: targetBackground, open: popoverPicker, pickerTarget: targetBackground}
	c := newTestController() // arrow tool: no fill
	s.reconcile(c)
	if s.target != targetForeground || s.open != popoverNone {
		t.Fatalf("target=%v open=%v", s.target, s.open)
	}
}

func TestColorPickerClosesWhenColourStopsApplying(t *testing.T) {
	var s toolbarState
	c := newTestController()
	c.SetTool(ToolRect)
	s.selectTarget(targetForeground)
	if s.open != popoverPicker {
		t.Fatal("picker should open")
	}
	c.SetTool(ToolBlur)
	s.reconcile(c)
	if s.open != popoverNone {
		t.Fatal("picker should close for the blur tool")
	}
}

func TestSizeListClosesWithoutText(t *testing.T) {
	s := toolbarState{open: popoverSizes}
	c := newTestController()
	c.SetTool(ToolText)
	s.reconcile(c)
	if s.open != popoverSizes {
		t.Fatal("size list should stay open for the text tool")
	}
	c.SetTool(ToolRect)
	s.reconcile(c)
	if s.open != popoverNone {
		t.Fatal("size list should close when text options hide")
	}
}

func TestToolbarHidesInapplicableControls(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolPen)
	pen := sectionsFor(c)
	c.SetTool(ToolBlur)
	blur := sectionsFor(c)
	if blur.colors {
		t.Error("blur tool shows colour controls")
	}
	if blur.count() >= pen.count() {
		t.Errorf("blur shows %d sections, want fewer than pen's %d", blur.count(), pen.count())
	}
}

func key(keyval uint, mods gdk.ModifierType) ui.Key { return ui.NewKey(keyval, mods) }

func TestEscapeClosesPopoverBeforeCancelling(t *testing.T) {
	var tb Toolbar
	c := newTestController()
	tb.open = popoverSizes
	if act, ok := HandleKey(key(gdk.KEY_Escape, 0), c, &tb); act != ActionNone || !ok || tb.PopoverOpen() {
		t.Fatalf("first Esc: action %v handled %v, popover open %v", act, ok, tb.PopoverOpen())
	}
	if act, _ := HandleKey(key(gdk.KEY_Escape, 0), c, &tb); act != ActionCancel {
		t.Fatalf("second Esc: action %v, want cancel", act)
	}
}

func TestFontSizeShortcuts(t *testing.T) {
	c := newTestController()
	c.SetTool(ToolText)
	// Shift+. arrives as ">" on most layouts, Shift+, as "<".
	HandleKey(key(gdk.KEY_greater, gdk.ControlMask|gdk.ShiftMask), c, nil)
	if c.FontSize() != 32 {
		t.Fatalf("font size = %v, want 32", c.FontSize())
	}
	HandleKey(key(gdk.KEY_less, gdk.ControlMask|gdk.ShiftMask), c, nil)
	if c.FontSize() != 24 {
		t.Fatalf("font size = %v, want 24", c.FontSize())
	}
	if _, ok := HandleKey(key(gdk.KEY_period, gdk.ControlMask), c, nil); ok || c.FontSize() != 24 {
		t.Fatalf("Ctrl+. without Shift changed the size to %v", c.FontSize())
	}
}

func TestToolShortcuts(t *testing.T) {
	c := newTestController()
	for _, info := range tools {
		if _, ok := HandleKey(key(info.keyval, 0), c, nil); !ok || c.Tool() != info.tool {
			t.Errorf("%s: tool %v (handled %v), want %v", gdk.KeyvalName(info.keyval), c.Tool(), ok, info.tool)
		}
	}
	c.SetTool(ToolRect)
	if _, ok := HandleKey(key(gdk.KEY_P, gdk.ShiftMask), c, nil); ok || c.Tool() != ToolRect {
		t.Errorf("Shift+P changed the tool to %v", c.Tool())
	}
}

func TestActionShortcuts(t *testing.T) {
	c := newTestController()
	for _, tc := range []struct {
		keyval uint
		mods   gdk.ModifierType
		want   Action
	}{
		{gdk.KEY_Return, 0, ActionCommit},
		{gdk.KEY_KP_Enter, 0, ActionCommit},
		{gdk.KEY_p, gdk.ControlMask, ActionPin},
	} {
		if act, _ := HandleKey(key(tc.keyval, tc.mods), c, nil); act != tc.want {
			t.Errorf("%s: action %v, want %v", gdk.KeyvalName(tc.keyval), act, tc.want)
		}
	}
}

func TestSwatchesSetTheTargetedColour(t *testing.T) {
	var s toolbarState
	c := newTestController()
	c.SetTool(ToolRect)
	s.setTargetColor(c, Palette[3])
	s.target = targetBackground
	s.setTargetColor(c, Palette[4])
	if c.Foreground() != Palette[3] || c.Background() != Palette[4] {
		t.Fatalf("fg=%v bg=%v", c.Foreground(), c.Background())
	}
}

func (s sections) count() int {
	n := 0
	for _, b := range []bool{s.colors, s.widths, s.text} {
		if b {
			n++
		}
	}
	return n
}
