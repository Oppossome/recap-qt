package pin

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
)

func testPin() *pinUI {
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{R: 0xff, A: 0xff}), image.Point{}, draw.Src)
	return newPinUI(context.Background(), img, Options{}, func() {})
}

// frames lays the pin out n times through a real input router, as a
// window would. It reports whether the pin asked to close.
func frames(p *pinUI, r *input.Router, n int) bool {
	var closed bool
	for range n {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Now:         time.Now(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(p.windowSize(1)),
			Source:      r.Source(),
		}
		closed = p.layout(gtx, nil) || closed
		r.Frame(&ops)
	}
	return closed
}

func press(r *input.Router, name key.Name) {
	r.Queue(key.Event{Name: name, State: key.Press})
}

func TestZoomKeysStepAndClamp(t *testing.T) {
	p := testPin()
	var r input.Router
	frames(p, &r, 2)

	press(&r, "+")
	frames(p, &r, 1)
	if p.state.zoom != 110 {
		t.Fatalf("+: zoom %d", p.state.zoom)
	}
	for range 50 {
		press(&r, "=")
	}
	frames(p, &r, 1)
	if p.state.zoom != zoomMax {
		t.Fatalf("clamp high: zoom %d", p.state.zoom)
	}
	if got := p.windowSize(1); got != image.Pt(802, 402) {
		t.Errorf("window at 400%%: %v", got)
	}
	for range 50 {
		press(&r, "-")
	}
	frames(p, &r, 1)
	if p.state.zoom != zoomMin {
		t.Fatalf("clamp low: zoom %d", p.state.zoom)
	}
	press(&r, "0")
	frames(p, &r, 1)
	if p.state.zoom != 100 {
		t.Fatalf("0: zoom %d", p.state.zoom)
	}
}

func TestScrollZoomsAndCtrlScrollFades(t *testing.T) {
	p := testPin()
	var r input.Router
	frames(p, &r, 2)
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(50, 50), Scroll: f32.Pt(0, -10)})
	frames(p, &r, 1)
	if p.state.zoom != 110 {
		t.Fatalf("scroll up: zoom %d", p.state.zoom)
	}
	r.Queue(pointer.Event{Kind: pointer.Scroll, Source: pointer.Mouse, Position: f32.Pt(50, 50), Scroll: f32.Pt(0, 10), Modifiers: key.ModCtrl})
	frames(p, &r, 1)
	if p.state.opacity != 90 || p.state.zoom != 110 {
		t.Fatalf("ctrl+scroll down: opacity %d zoom %d", p.state.opacity, p.state.zoom)
	}
}

func TestOpacityKeys(t *testing.T) {
	p := testPin()
	var r input.Router
	frames(p, &r, 2)
	press(&r, "3")
	frames(p, &r, 1)
	if p.state.opacity != 30 {
		t.Fatalf("3: opacity %d", p.state.opacity)
	}
	press(&r, "0")
	frames(p, &r, 1)
	if p.state.opacity != 100 {
		t.Fatalf("0: opacity %d", p.state.opacity)
	}
	p.opacityOK = false
	press(&r, "5")
	frames(p, &r, 1)
	if p.state.opacity != 100 {
		t.Fatalf("unsupported: opacity changed to %d", p.state.opacity)
	}
}

func TestEscapeClosesMenuThenPin(t *testing.T) {
	p := testPin()
	var r input.Router
	frames(p, &r, 2)
	r.Queue(pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonSecondary, Position: f32.Pt(20, 20)})
	frames(p, &r, 1)
	if !p.menuOpen {
		t.Fatal("right-click did not open the menu")
	}
	if got := p.windowSize(1); got.Y < p.menuSize(1).Y {
		t.Errorf("window %v does not fit the menu %v", got, p.menuSize(1))
	}
	press(&r, key.NameEscape)
	if frames(p, &r, 1) || p.menuOpen {
		t.Fatalf("first Esc should only close the menu (open=%v)", p.menuOpen)
	}
	press(&r, key.NameEscape)
	if !frames(p, &r, 1) {
		t.Fatal("second Esc should close the pin")
	}
}

func TestNextOpacityCycles(t *testing.T) {
	m := newModel()
	var got []int
	for range 6 {
		m.nextOpacity()
		got = append(got, m.opacity)
	}
	want := []int{80, 60, 40, 20, 100, 80}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("cycle = %v, want %v", got, want)
		}
	}
}

// TestHeadlessRender draws a pin at 50% and checks the border and image.
func TestHeadlessRender(t *testing.T) {
	p := testPin()
	p.state.zoomBy(-5) // 50%
	size := p.windowSize(1)
	win, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skipf("no headless GPU: %v", err)
	}
	defer win.Release()
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size)}
	p.layout(gtx, nil)
	if err := win.Frame(&ops); err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(image.Rectangle{Max: size})
	if err := win.Screenshot(out); err != nil {
		t.Fatal(err)
	}
	if size != image.Pt(102, 52) {
		t.Fatalf("size %v", size)
	}
	if c := out.RGBAAt(50, 25); c.R < 0xf0 || c.G > 0x10 {
		t.Errorf("image centre = %v, want red", c)
	}
	edge, bg := out.RGBAAt(0, 25), windowBg
	if edge.R <= bg.R+0x10 || edge.R > 0x90 { // Gio blends in linear light
		t.Errorf("border pixel = %v, want a faint light line over %v", edge, bg)
	}
}
