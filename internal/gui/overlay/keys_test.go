package overlay

import (
	"image"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/Oppossome/goshot/internal/annotate"
	"github.com/Oppossome/goshot/internal/gui/editor"
)

// frames lays the overlay out n times through a real input router, the way
// a window would, so focus and key routing behave as in the application.
func frames(o *overlayUI, r *input.Router, n int) outcome {
	var res outcome
	for range n {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Now:         time.Now(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1200, 900)),
			Source:      r.Source(),
		}
		res = o.layout(gtx)
		r.Frame(&ops)
	}
	return res
}

func annotatingOverlay(t *testing.T) (*overlayUI, *editor.Controller) {
	t.Helper()
	// Large enough that the toolbar sits below the selection, not over it.
	o := newOverlayUI(Input{Image: image.NewRGBA(image.Rect(0, 0, 1200, 900))})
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
	var r input.Router
	frames(o, &r, 3) // establish keyboard focus

	r.Queue(key.Event{Name: key.NameDeleteForward, State: key.Press})
	frames(o, &r, 1)
	if n := len(c.History().Current().Shapes); n != 0 {
		t.Fatalf("Delete did not remove the selected shape: %d shapes left", n)
	}
}

func TestEscapeDeselectsThenCancels(t *testing.T) {
	o, c := annotatingOverlay(t)
	var r input.Router
	frames(o, &r, 3)

	r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	if res := frames(o, &r, 1); res != outcomePending || c.Selected() != -1 {
		t.Fatalf("first Esc: outcome %v, selected %d", res, c.Selected())
	}
	r.Queue(key.Event{Name: key.NameEscape, State: key.Press})
	if res := frames(o, &r, 1); res != outcomeCancelled {
		t.Fatalf("second Esc: outcome %v, want cancelled", res)
	}
}

func TestEnterCommits(t *testing.T) {
	o, _ := annotatingOverlay(t)
	var r input.Router
	frames(o, &r, 3)

	r.Queue(key.Event{Name: key.NameReturn, State: key.Press})
	if res := frames(o, &r, 1); res != outcomeFinished || o.result.Action != Commit {
		t.Fatalf("outcome %v action %v err %v", res, o.result.Action, o.resultErr)
	}
	if o.result.Image.Rect.Size() != image.Pt(300, 200) {
		t.Fatalf("result size %v", o.result.Image.Rect.Size())
	}
}

func TestHandToolDragsSelection(t *testing.T) {
	o, c := annotatingOverlay(t) // rect at (100,100)-(200,200), selection (50,50)-(350,250)
	var r input.Router
	frames(o, &r, 3)

	// Drag empty space inside the selection: the selection moves, the shape
	// stays. The router turns Moves with a button held into Drag events.
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(300, 220)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(330, 240)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(340, 250)},
	)
	frames(o, &r, 1)
	if o.annotation.sel != image.Rect(90, 80, 390, 280) {
		t.Fatalf("selection = %v", o.annotation.sel)
	}
	if got := c.History().Current().Shapes[0].Bounds().Image(); got != image.Rect(97, 97, 203, 203) {
		t.Fatalf("shape moved with the selection: %v", got)
	}

	// Dragging a shape still moves the shape, not the selection.
	sel := o.annotation.sel
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(150, 150)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(170, 150)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(170, 150)},
	)
	frames(o, &r, 1)
	if o.annotation.sel != sel {
		t.Fatalf("selection moved while dragging a shape: %v", o.annotation.sel)
	}
	if got := c.History().Current().Shapes[0].(annotate.Box).R.Min; got != annotate.Pt(120, 100) {
		t.Fatalf("shape min = %v, want (120,100)", got)
	}
}

func TestSelectOnlyFinishesOnSelection(t *testing.T) {
	o := newOverlayUI(Input{Image: image.NewRGBA(image.Rect(0, 0, 1200, 900)), SelectOnly: true})
	var r input.Router
	frames(o, &r, 2)
	r.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(100, 100)},
		pointer.Event{Kind: pointer.Move, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: f32.Pt(400, 300)},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Position: f32.Pt(400, 300)},
	)
	if res := frames(o, &r, 1); res != outcomeFinished {
		t.Fatalf("outcome %v, want finished", res)
	}
	if o.annotation.active || o.result.Rect != image.Rect(100, 100, 401, 301) || o.result.Image != nil {
		t.Fatalf("annotating %v result %+v", o.annotation.active, o.result)
	}
}
