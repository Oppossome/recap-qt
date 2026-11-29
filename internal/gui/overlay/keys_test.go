package overlay

import (
	"image"
	"testing"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/annotate"
	"github.com/Oppossome/goshot/internal/gui/editor"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

func key(code qt.Key, mods qt.KeyboardModifier) ui.Key { return ui.NewKey(code, mods) }

// dragTo presses at from, drags to to and releases there, as the Qt
// mouse events do, and returns the release's outcome.
func dragTo(o *overlayUI, from, to image.Point) outcome {
	if res := o.press(float64(from.X), float64(from.Y), time.Now()); res != outcomePending {
		return res
	}
	o.drag(float64(to.X), float64(to.Y), false)
	return o.release(float64(to.X), float64(to.Y), false)
}

func newTestOverlay(in Input) *overlayUI {
	in.Image = image.NewRGBA(image.Rect(0, 0, 1200, 900))
	return newOverlayUI(in)
}

func annotatingOverlay(t *testing.T) (*overlayUI, *editor.Controller) {
	t.Helper()
	o := newTestOverlay(Input{})
	o.startAnnotating(image.Rect(50, 50, 350, 250))
	c := o.annotation.ctrl
	c.SetTool(editor.ToolRect)
	c.Press(annotate.Pt(100, 100))
	c.Release(annotate.Pt(200, 200), false)
	c.SetTool(editor.ToolSelect)
	c.Press(annotate.Pt(150, 150))
	c.Release(annotate.Pt(150, 150), false)
	if c.Selected() != 0 {
		t.Fatalf("setup: selected = %d", c.Selected())
	}
	return o, c
}

func TestDeleteKeyRemovesSelectedShape(t *testing.T) {
	o, c := annotatingOverlay(t)
	o.key(key(qt.Key_Delete, 0))
	if n := len(c.History().Current().Shapes); n != 0 {
		t.Fatalf("Delete did not remove the selected shape: %d shapes left", n)
	}
}

func TestEscapeDeselectsThenCancels(t *testing.T) {
	o, c := annotatingOverlay(t)
	if res := o.key(key(qt.Key_Escape, 0)); res != outcomePending || c.Selected() != -1 {
		t.Fatalf("first Esc: outcome %v, selected %d", res, c.Selected())
	}
	if res := o.key(key(qt.Key_Escape, 0)); res != outcomeCancelled {
		t.Fatalf("second Esc: outcome %v, want cancelled", res)
	}
}

func TestEnterCommits(t *testing.T) {
	o, _ := annotatingOverlay(t)
	if res := o.key(key(qt.Key_Return, 0)); res != outcomeFinished || o.result.Action != Commit {
		t.Fatalf("outcome %v action %v err %v", res, o.result.Action, o.resultErr)
	}
	if o.result.Image.Rect.Size() != image.Pt(300, 200) {
		t.Fatalf("result size %v", o.result.Image.Rect.Size())
	}
}

func TestHandToolDragsSelection(t *testing.T) {
	o, c := annotatingOverlay(t) // rect at (100,100)-(200,200), selection (50,50)-(350,250)

	// Drag empty space inside the selection: the selection moves, the shape
	// stays.
	o.press(300, 220, time.Now())
	o.drag(330, 240, false)
	o.release(340, 250, false)
	if o.annotation.sel != image.Rect(90, 80, 390, 280) {
		t.Fatalf("selection = %v", o.annotation.sel)
	}
	if got := c.History().Current().Shapes[0].Bounds().Image(); got != image.Rect(97, 97, 203, 203) {
		t.Fatalf("shape moved with the selection: %v", got)
	}

	// Dragging a shape still moves the shape, not the selection. The press
	// is well after the first, so it is not a double-click.
	sel := o.annotation.sel
	o.press(150, 150, time.Now().Add(time.Second))
	o.drag(170, 150, false)
	o.release(170, 150, false)
	if o.annotation.sel != sel {
		t.Fatalf("selection moved while dragging a shape: %v", o.annotation.sel)
	}
	if got := c.History().Current().Shapes[0].(annotate.Box).R.Min; got != annotate.Pt(120, 100) {
		t.Fatalf("shape min = %v, want (120,100)", got)
	}
}

func TestSelectionHandleResizes(t *testing.T) {
	o, _ := annotatingOverlay(t)
	o.press(350, 250, time.Now()) // bottom-right handle
	o.drag(400, 300, false)
	o.release(400, 300, false)
	if o.annotation.sel != image.Rect(50, 50, 400, 300) {
		t.Fatalf("selection = %v", o.annotation.sel)
	}
}

func TestRecordModeFinishesOnSelection(t *testing.T) {
	o := newTestOverlay(Input{Mode: ModeRecord, Audio: AudioChoice{Mic: true}})
	if res := dragTo(o, image.Pt(100, 100), image.Pt(400, 300)); res != outcomeFinished {
		t.Fatalf("outcome %v, want finished", res)
	}
	if o.result.Mode != ModeRecord || o.result.Audio != (AudioChoice{Mic: true}) {
		t.Fatalf("result mode %v audio %+v", o.result.Mode, o.result.Audio)
	}
	if o.annotation.active || o.result.Rect != image.Rect(100, 100, 401, 301) || o.result.Image != nil {
		t.Fatalf("annotating %v result %+v", o.annotation.active, o.result)
	}
}

func TestRightClickCancelsSelection(t *testing.T) {
	o := newTestOverlay(Input{})
	if res := o.secondaryPress(); res != outcomeCancelled {
		t.Fatalf("right-click: outcome %v, want cancelled", res)
	}
	a, _ := annotatingOverlay(t)
	if res := a.secondaryPress(); res != outcomePending {
		t.Fatalf("right-click while annotating: outcome %v, want pending", res)
	}
}

func TestCtrlPPinsWithoutPenTool(t *testing.T) {
	o, c := annotatingOverlay(t)
	if res := o.key(key(qt.Key_P, qt.ControlModifier)); res != outcomeFinished {
		t.Fatalf("Ctrl+P: outcome %v, want finished", res)
	}
	if o.result.Action != PinOnly || o.result.Image == nil {
		t.Fatalf("Ctrl+P: action %v, image %v", o.result.Action, o.result.Image != nil)
	}
	if c.Tool() == editor.ToolPen {
		t.Error("Ctrl+P also selected the pen tool")
	}
}

func TestModeKeysPickTheMode(t *testing.T) {
	o := newTestOverlay(Input{SystemAudioAvailable: true})

	// Audio toggles do nothing outside Record mode.
	o.key(key(qt.Key_M, 0))
	if o.bar.audio.Mic {
		t.Fatal("M toggled the mic outside Record mode")
	}
	for _, k := range []qt.Key{qt.Key_3, qt.Key_M, qt.Key_A} {
		o.key(key(k, 0))
	}
	if o.bar.mode != ModeRecord || o.bar.audio != (AudioChoice{System: true, Mic: true}) {
		t.Fatalf("mode %v audio %+v", o.bar.mode, o.bar.audio)
	}
	o.key(key(qt.Key_2, qt.KeypadModifier))
	if res := dragTo(o, image.Pt(100, 300), image.Pt(400, 500)); res != outcomeFinished || o.result.Mode != ModeText {
		t.Fatalf("outcome %v mode %v", res, o.result.Mode)
	}
}

func TestSystemAudioNeedsSupport(t *testing.T) {
	o := newTestOverlay(Input{Mode: ModeRecord, Audio: AudioChoice{System: true}})
	if o.bar.audio.System {
		t.Fatal("system audio enabled although unavailable")
	}
	o.bar.handleKey(key(qt.Key_A, 0))
	if o.bar.audio.System {
		t.Fatal("A enabled unavailable system audio")
	}
}

func TestScreenshotModeAnnotates(t *testing.T) {
	o := newTestOverlay(Input{})
	if res := dragTo(o, image.Pt(100, 300), image.Pt(400, 500)); res != outcomePending || !o.annotation.active {
		t.Fatalf("outcome %v annotating %v", res, o.annotation.active)
	}
}

func TestEscapeCancelsSelection(t *testing.T) {
	o := newTestOverlay(Input{})
	if res := o.key(key(qt.Key_Escape, 0)); res != outcomeCancelled {
		t.Fatalf("Esc: outcome %v, want cancelled", res)
	}
}

func TestScaledWindowMapsToImagePixels(t *testing.T) {
	o := newTestOverlay(Input{Mode: ModeText})
	o.resize(600, 450) // half the image size
	if res := dragTo(o, image.Pt(50, 50), image.Pt(200, 150)); res != outcomeFinished {
		t.Fatalf("outcome %v", res)
	}
	if o.result.Rect != image.Rect(100, 100, 401, 301) {
		t.Fatalf("rect %v, want image pixels (100,100)-(401,301)", o.result.Rect)
	}
}

func TestResultKeepsAnnotationsEditable(t *testing.T) {
	o, _ := annotatingOverlay(t) // rect at (100,100)-(200,200), selection at (50,50)
	o.key(key(qt.Key_Return, 0))
	r := o.result
	if r.Base == nil || r.Base.Rect.Size() != image.Pt(300, 200) {
		t.Fatalf("base = %v", r.Base)
	}
	if len(r.Shapes.Shapes) != 1 {
		t.Fatalf("shapes = %d, want 1", len(r.Shapes.Shapes))
	}
	if got := r.Shapes.Shapes[0].(annotate.Box).R.Min; got != annotate.Pt(50, 50) {
		t.Errorf("shape min = %v, want (50,50) in selection pixels", got)
	}
}
