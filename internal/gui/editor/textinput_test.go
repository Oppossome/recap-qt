package editor

import (
	"math"
	"testing"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/annotate"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// typeKey sends a key press with its text to the field.
func typeKey(in *TextInput, code qt.Key, mods qt.KeyboardModifier, text string) {
	ev := qt.NewQKeyEvent3(qt.QEvent__KeyPress, int(code), mods, text)
	defer ev.Delete()
	qt.QCoreApplication_SendEvent(in.edit.QObject, ev.QEvent)
}

func TestTextInputEnterAddsLineCtrlEnterCommits(t *testing.T) {
	ui.Invoke(func() {
		host := qt.NewQWidget2()
		defer host.Delete()
		c := NewController()
		c.SetTool(ToolText)
		c.Press(annotate.Pt(50, 50))
		in := NewTextInput(host, c, func() {})
		in.Sync(Viewport{Scale: 1})
		if !in.Editing() {
			t.Fatal("the field did not open for the new text")
		}

		typeKey(in, qt.Key_A, 0, "a")
		typeKey(in, qt.Key_Return, 0, "\r")
		typeKey(in, qt.Key_B, 0, "b")
		if got := c.Text(); got == nil || got.Text != "a\nb" {
			t.Fatalf("text after a, Enter, b = %+v, want \"a\\nb\"", got)
		}

		esc := qt.NewQKeyEvent(qt.QEvent__KeyPress, int(qt.Key_Escape), 0)
		defer esc.Delete()
		qt.QCoreApplication_SendEvent(in.edit.QObject, esc.QEvent)
		if esc.IsAccepted() {
			t.Error("the field kept Esc; the window needs it to finish the text")
		}

		typeKey(in, qt.Key_Return, qt.ControlModifier, "\r")
		if c.Text() != nil {
			t.Fatal("Ctrl+Enter did not finish the text")
		}
		shapes := c.History().Current().Shapes
		if len(shapes) != 1 || shapes[0].(annotate.Text).Text != "a\nb" {
			t.Fatalf("committed shapes = %+v, want one text \"a\\nb\"", shapes)
		}
	})
}

// TestAnnotationFontMatchesRenderer checks that typed text is as wide as
// the box measured for it, which the renderer's font decides.
func TestAnnotationFontMatchesRenderer(t *testing.T) {
	const px, sample = 40, "Hello, World 123"
	want, err := annotate.LayoutText(sample, px)
	if err != nil {
		t.Fatal(err)
	}
	got := ui.Call(func() float64 {
		m := qt.NewQFontMetricsF(annotationFont(px))
		defer m.Delete()
		return m.HorizontalAdvance(sample)
	})
	if math.Abs(got-want.Width) > want.Width*0.02 {
		t.Errorf("Qt width %.1f, renderer width %.1f: the field's font does not match", got, want.Width)
	}
}
