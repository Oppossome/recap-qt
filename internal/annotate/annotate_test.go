package annotate

import (
	"encoding/json"
	"image/color"
	"math"
	"reflect"
	"testing"
)

var red = Style{Color: color.NRGBA{R: 255, A: 255}, Width: 4}

func approx(a, b Point) bool { return math.Abs(a.X-b.X) < 1e-9 && math.Abs(a.Y-b.Y) < 1e-9 }

func TestHistoryUndoRedo(t *testing.T) {
	h := NewHistory()
	a := Box{K: KindRect, R: RectFromPoints(Pt(0, 0), Pt(10, 10)), S: red}
	b := Counter{Center: Pt(5, 5), N: 1, S: red}

	h.Apply(h.Current().WithShape(a))
	h.Apply(h.Current().WithShape(b))
	if len(h.Current().Shapes) != 2 || h.Version() != 2 {
		t.Fatalf("after apply: %d shapes, version %d", len(h.Current().Shapes), h.Version())
	}
	if !h.Undo() || len(h.Current().Shapes) != 1 {
		t.Fatal("undo should remove the counter")
	}
	if !h.Redo() || len(h.Current().Shapes) != 2 {
		t.Fatal("redo should restore the counter")
	}
	h.Undo()
	h.Apply(h.Current().WithoutShape(0)) // new branch clears redo
	if h.CanRedo() {
		t.Fatal("apply must clear redo")
	}
	if len(h.Current().Shapes) != 0 {
		t.Fatalf("shapes = %v", h.Current().Shapes)
	}
	h.Undo()
	h.Undo()
	if h.Undo() || h.CanUndo() {
		t.Fatal("undo past the start must be a no-op")
	}
}

func TestStateCopiesDoNotAlias(t *testing.T) {
	s0 := State{}.WithShape(Counter{N: 1, S: red})
	s1 := s0.WithReplaced(0, Counter{N: 9, S: red})
	if s0.Shapes[0].(Counter).N != 1 {
		t.Fatal("WithReplaced modified the original state")
	}
	crop := RectFromPoints(Pt(1, 1), Pt(5, 5))
	s2 := s1.WithCrop(&crop)
	crop.Max.X = 100
	if s2.Crop.Max.X != 5 || s1.Crop != nil {
		t.Fatal("crop aliasing")
	}
}

func TestBoxHandlesKeepOppositeCorner(t *testing.T) {
	b := Box{K: KindRect, R: RectFromPoints(Pt(10, 10), Pt(20, 30)), S: red}
	// Drag the bottom-right handle past the top-left corner.
	got := b.WithHandle(2, Pt(0, 5)).(Box).R
	if want := RectFromPoints(Pt(0, 5), Pt(10, 10)); got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestHitTesting(t *testing.T) {
	seg := Segment{K: KindLine, A: Pt(0, 0), B: Pt(100, 0), S: red}
	if !seg.Hit(Pt(50, 3), 1) || seg.Hit(Pt(50, 10), 1) {
		t.Error("segment hit")
	}
	ell := Box{K: KindEllipse, R: RectFromPoints(Pt(0, 0), Pt(100, 50)), S: Style{Width: 0.0001}}
	if !ell.Hit(Pt(50, 25), 0) || ell.Hit(Pt(2, 2), 0) {
		t.Error("ellipse hit")
	}
	pen := Stroke{K: KindPen, Points: []Point{Pt(0, 0), Pt(10, 10), Pt(20, 0)}, S: red}
	if !pen.Hit(Pt(15, 5), 0.5) || pen.Hit(Pt(10, 0), 0.5) {
		t.Error("pen hit")
	}
	s := State{}.WithShape(Box{K: KindRect, R: RectFromPoints(Pt(0, 0), Pt(50, 50)), S: red}).
		WithShape(Counter{Center: Pt(25, 25), N: 1, S: red})
	if got := s.HitTest(Pt(25, 25), 0); got != 1 {
		t.Errorf("topmost hit = %d, want 1", got)
	}
	if got := s.HitTest(Pt(200, 200), 0); got != -1 {
		t.Errorf("miss = %d", got)
	}
}

func TestTranslateDoesNotMutateStrokePoints(t *testing.T) {
	pen := Stroke{K: KindPen, Points: []Point{Pt(0, 0), Pt(1, 1)}, S: red}
	moved := pen.Translate(Pt(5, 5)).(Stroke)
	if pen.Points[0] != Pt(0, 0) || moved.Points[0] != Pt(5, 5) {
		t.Fatal("translate aliased point slice")
	}
}

func TestSnapping(t *testing.T) {
	if got := SnapSquare(Pt(0, 0), Pt(10, -4)); got != Pt(10, -10) {
		t.Errorf("square: %v", got)
	}
	if got := SnapAngle(Pt(0, 0), Pt(10, 1)); !approx(got, Pt(math.Hypot(10, 1), 0)) {
		t.Errorf("angle 0: %v", got)
	}
	got := SnapAngle(Pt(0, 0), Pt(10, 9))
	if math.Abs(got.X-got.Y) > 1e-9 {
		t.Errorf("angle 45: %v", got)
	}
}

func TestNextCounter(t *testing.T) {
	shapes := []Shape{Counter{N: 2, S: red}, Box{K: KindRect, S: red}, Counter{N: 5, S: red}}
	if got := NextCounter(shapes); got != 6 {
		t.Fatalf("got %d", got)
	}
	if got := NextCounter(nil); got != 1 {
		t.Fatalf("empty: got %d", got)
	}
}

func TestTextLayout(t *testing.T) {
	l, err := LayoutText("Hi\nthere", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Lines) != 2 || l.Width <= 0 || l.LineHeight < 20 || l.Height() != 2*l.LineHeight {
		t.Fatalf("layout = %+v", l)
	}
	short, _ := LayoutText("Hi", 20)
	if short.Width >= l.Width {
		t.Fatal("widest line should determine width")
	}
}

func TestJSONRoundTrip(t *testing.T) {
	crop := RectFromPoints(Pt(1, 2), Pt(300, 200))
	in := State{Crop: &crop, Shapes: []Shape{
		Box{K: KindRect, R: RectFromPoints(Pt(0, 0), Pt(10, 10)), S: red},
		Box{K: KindBlur, R: RectFromPoints(Pt(5, 5), Pt(50, 50)), S: red},
		Segment{K: KindArrow, A: Pt(1, 1), B: Pt(40, 40), S: red},
		Stroke{K: KindHighlighter, Points: []Point{Pt(0, 0), Pt(3, 4)}, S: red},
		Text{Pos: Pt(7, 7), Text: "hello\nworld", S: Style{Color: red.Color, Fill: color.NRGBA{B: 200, A: 128}, Width: 24}},
		Counter{Center: Pt(9, 9), N: 3, S: red},
	}}
	data, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out State
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in, out) {
		t.Fatalf("round trip mismatch:\n in=%#v\nout=%#v", in, out)
	}
}

func TestJSONRejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"version":    `{"version":99,"shapes":[]}`,
		"type":       `{"version":1,"shapes":[{"type":"star","data":{}}]}`,
		"box kind":   `{"version":1,"shapes":[{"type":"box","data":{"kind":"arrow","style":{"width":2}}}]}`,
		"zero width": `{"version":1,"shapes":[{"type":"counter","data":{"n":1,"style":{"width":0}}}]}`,
	}
	for name, in := range cases {
		var s State
		if err := json.Unmarshal([]byte(in), &s); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestHistoryAmendMergesIntoLastStep(t *testing.T) {
	h := NewHistory()
	h.Apply(h.Current().WithShape(Counter{N: 1, S: red}))
	v := h.Version()
	h.Apply(h.Current().WithReplaced(0, Counter{N: 1, S: Style{Color: red.Color, Width: 5}}))
	h.Amend(h.Current().WithReplaced(0, Counter{N: 1, S: Style{Color: red.Color, Width: 9}}))
	if h.Version() != v+2 || h.Current().Shapes[0].Style().Width != 9 {
		t.Fatalf("version %d width %v", h.Version(), h.Current().Shapes[0].Style().Width)
	}
	h.Undo() // one undo reverts both the apply and the amend
	if h.Current().Shapes[0].Style().Width != 4 {
		t.Fatalf("after undo width = %v, want 4", h.Current().Shapes[0].Style().Width)
	}
}

func TestFillOmittedFromJSONWhenUnset(t *testing.T) {
	data, err := json.Marshal(Style{Color: red.Color, Width: 2})
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"color":{"R":255,"G":0,"B":0,"A":255},"width":2}` {
		t.Fatalf("json = %s", data)
	}
	if (Style{}).HasFill() || !(Style{Fill: color.NRGBA{A: 1}}).HasFill() {
		t.Fatal("HasFill")
	}
}
