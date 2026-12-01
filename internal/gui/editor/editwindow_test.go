package editor

import (
	"image"
	"image/color"
	"image/draw"
	"os"
	"testing"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/annotate"
	"github.com/Oppossome/recap-qt/internal/beautify"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/gui/ui/uitest"
)

func TestMain(m *testing.M) { uitest.Main(m) }

func testEdit(t *testing.T, on bool) *editState {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{R: 0xff, A: 0xff}), image.Point{}, draw.Src)
	style := beautify.Style{Background: beautify.Solid{Color: color.NRGBA{B: 0xff, A: 0xff}}, Padding: 200, Aspect: beautify.AspectAuto}
	return newEditState(Input{Image: img, Style: style, Beautify: on})
}

func TestOutputSizeFollowsBeautify(t *testing.T) {
	e := testEdit(t, true)
	if got := e.outputSize(); got != image.Pt(2000, 1300) {
		t.Errorf("framed = %v, want 2000x1300", got)
	}
	e.style.Aspect = beautify.Aspect16x9
	if got := e.outputSize(); got != image.Pt(2312, 1300) {
		t.Errorf("16:9 = %v, want 2312x1300", got)
	}
	e.beautifyOn = false
	if got := e.outputSize(); got != image.Pt(1600, 900) {
		t.Errorf("Beautify off = %v, want the screenshot's 1600x900", got)
	}
}

func TestFinishAppliesAnnotationsAndFrame(t *testing.T) {
	for _, on := range []bool{true, false} {
		e := testEdit(t, on)
		e.ctrl.SetTool(ToolRect)
		e.ctrl.SetBackground(color.NRGBA{G: 0xff, A: 0xff})
		e.ctrl.Press(annotate.Pt(100, 100))
		e.ctrl.Drag(annotate.Pt(300, 300), false)
		e.ctrl.Release(annotate.Pt(300, 300), false)
		if !e.finish() {
			t.Fatalf("on=%v: finish failed", on)
		}
		off := image.Point{}
		if on {
			off = image.Pt(200, 200)
		}
		if got := e.result.Rect.Size(); got != e.outputSize() {
			t.Errorf("on=%v: result %v, want %v", on, got, e.outputSize())
		}
		if c := e.result.RGBAAt(off.X+200, off.Y+200); c.G != 0xff || c.R != 0 {
			t.Errorf("on=%v: inside the filled rectangle = %v, want green", on, c)
		}
		if on {
			if c := e.result.RGBAAt(10, 10); c.B != 0xff {
				t.Errorf("padding = %v, want the blue background", c)
			}
		}
	}
}

func TestPreviewViewportMatchesFrame(t *testing.T) {
	e := testEdit(t, true)
	ui.Invoke(e.refreshPreview)
	dst, vp := e.layout(image.Pt(1240, 940))
	// The image's top-left corner sits inside the frame by the padding.
	corner := vp.ToScreen(annotate.Pt(0, 0))
	if float64(dst.Min.X) >= corner.X || float64(dst.Min.Y) >= corner.Y {
		t.Errorf("image corner %v is not inside the frame %v", corner, dst)
	}
	back := vp.ToImage(corner.X, corner.Y)
	if back.X > 0.01 || back.Y > 0.01 {
		t.Errorf("round trip of the corner = %v", back)
	}
}

func TestShadowSliderTurnsOff(t *testing.T) {
	e := testEdit(t, true)
	e.setShadow(32)
	if e.style.Shadow.Blur != 32 || e.style.Shadow.OffsetY != 12 {
		t.Errorf("shadow = %+v", e.style.Shadow)
	}
	e.setShadow(0)
	if !e.style.Shadow.IsZero() {
		t.Errorf("shadow 0 = %+v, want off", e.style.Shadow)
	}
}

func TestFillChoice(t *testing.T) {
	red := color.NRGBA{R: 0xff, A: 0xff}
	for _, choice := range []string{"none", "soft", "solid"} {
		if got := fillChoice(fillColor(choice, red)); got != choice {
			t.Errorf("fillChoice(fillColor(%q)) = %q", choice, got)
		}
	}
}

func TestHandleQtKey(t *testing.T) {
	c := NewController()
	if !HandleKey(ui.NewKey(qt.Key_R, 0), c) || c.Tool() != ToolRect {
		t.Errorf("R: tool %v, want rectangle", c.Tool())
	}
	if HandleKey(ui.NewKey(qt.Key_R, qt.ShiftModifier), c) {
		t.Error("Shift+R was used")
	}
	if !HandleKey(ui.NewKey(qt.Key_Z, qt.ControlModifier), c) {
		t.Error("Ctrl+Z was not used")
	}
	if HandleKey(ui.NewKey(qt.Key_Return, 0), c) {
		t.Error("Enter is the window's, not the editor's")
	}
}

// TestRenderWindow saves the editor window to RECAPQT_EDITOR_SHOT, for
// checking the layout by eye.
func TestRenderWindow(t *testing.T) {
	out := os.Getenv("RECAPQT_EDITOR_SHOT")
	if out == "" {
		t.Skip("set RECAPQT_EDITOR_SHOT=out.png to render the window")
	}
	e := testEdit(t, true)
	e.style = beautify.Default()
	ui.Invoke(func() {
		e.build()
		e.win.Resize(1100, 800)
		qt.QCoreApplication_ProcessEvents()
		e.ctrl.SetTool(ToolArrow)
		e.ctrl.Press(annotate.Pt(1200, 500))
		e.ctrl.Drag(annotate.Pt(500, 250), false)
		e.ctrl.Release(annotate.Pt(500, 250), false)
		e.sync()
		qt.QCoreApplication_ProcessEvents()
		if !e.win.Grab().Save(out) {
			t.Errorf("could not save %s", out)
		}
		e.win.Close()
	})
}

func TestInspectorScrollbarDoesNotCoverContent(t *testing.T) {
	e := testEdit(t, true)
	e.build()
	for _, height := range []int{2000, 300} {
		w := e.buildInspector()
		scroll := qt.UnsafeNewQScrollArea(w.UnsafePointer())
		w.Resize(w.Width(), height)
		w.Show()
		qt.QCoreApplication_ProcessEvents()
		if wantBar := height == 300; scroll.VerticalScrollBar().IsVisible() != wantBar {
			t.Fatalf("height %d: scrollbar visible = %v, want %v", height, !wantBar, wantBar)
		}
		content := scroll.Widget()
		if got, need := scroll.Viewport().Width(), content.MinimumSizeHint().Width(); got < need {
			t.Errorf("height %d: viewport %dpx is narrower than the content's %dpx", height, got, need)
		}
		if got := scroll.Viewport().Width(); got < panelWidth {
			t.Errorf("height %d: viewport %dpx is narrower than the panel's %dpx", height, got, panelWidth)
		}
		w.Close()
	}
}

// TestInspectorRefitsAfterRelayout checks that the inspector is resized when
// its inputs change after it was first sized: here the content is laid out
// again (a font change) before the window is shown and the stylesheet gives
// the scroll area its frame. A fit done only at build time leaves the
// viewport narrower than the content.
func TestInspectorRefitsAfterRelayout(t *testing.T) {
	e := testEdit(t, true)
	e.build()
	w := e.buildInspector()
	scroll := qt.UnsafeNewQScrollArea(w.UnsafePointer())
	content := scroll.Widget()
	font := content.Font()
	font.SetPointSizeF(font.PointSizeF() * 2)
	content.SetFont(font)
	w.Resize(w.Width(), 4000)
	w.Show()
	qt.QCoreApplication_ProcessEvents()
	need := content.MinimumSizeHint().Width()
	if need <= panelWidth {
		t.Fatalf("content's %dpx is not wider than the panel's %dpx, so the panel's width does not depend on the fit", need, panelWidth)
	}
	if got := scroll.Viewport().Width(); got < need {
		t.Errorf("viewport %dpx is narrower than the content's %dpx", got, need)
	}
	w.Close()
}
