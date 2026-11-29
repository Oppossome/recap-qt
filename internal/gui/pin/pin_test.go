package pin

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/gui/ui"
	"github.com/Oppossome/goshot/internal/gui/ui/uitest"
)

func TestMain(m *testing.M) { uitest.Main(m) }

func press(c *controls, code qt.Key, mods qt.KeyboardModifier) action {
	return c.key(ui.NewKey(code, mods), false)
}

func TestZoomKeysStepAndClamp(t *testing.T) {
	c := newControls()
	press(&c, qt.Key_Plus, qt.ShiftModifier)
	if c.state.zoom != 110 {
		t.Fatalf("+: zoom %d", c.state.zoom)
	}
	for range 50 {
		press(&c, qt.Key_Equal, 0)
	}
	if c.state.zoom != zoomMax {
		t.Fatalf("clamp high: zoom %d", c.state.zoom)
	}
	if got := c.state.imageSize(image.Pt(200, 100)); got != image.Pt(800, 400) {
		t.Errorf("image at 400%%: %v", got)
	}
	for range 50 {
		press(&c, qt.Key_Minus, 0)
	}
	if c.state.zoom != zoomMin {
		t.Fatalf("clamp low: zoom %d", c.state.zoom)
	}
	press(&c, qt.Key_0, 0)
	if c.state.zoom != 100 {
		t.Fatalf("0: zoom %d", c.state.zoom)
	}
}

func TestScrollZoomsAndCtrlScrollFades(t *testing.T) {
	c := newControls()
	c.scroll(-1, false)
	if c.state.zoom != 110 {
		t.Fatalf("scroll up: zoom %d", c.state.zoom)
	}
	c.scroll(1, true)
	if c.state.opacity != 90 || c.state.zoom != 110 {
		t.Fatalf("ctrl+scroll down: opacity %d zoom %d", c.state.opacity, c.state.zoom)
	}
}

func TestOpacityKeys(t *testing.T) {
	c := newControls()
	press(&c, qt.Key_3, 0)
	if c.state.opacity != 30 {
		t.Fatalf("3: opacity %d", c.state.opacity)
	}
	press(&c, qt.Key_0, 0)
	if c.state.opacity != 100 {
		t.Fatalf("0: opacity %d", c.state.opacity)
	}
	press(&c, qt.Key_7, qt.KeypadModifier)
	if c.state.opacity != 70 {
		t.Fatalf("keypad 7: opacity %d", c.state.opacity)
	}
	c.state.setOpacity(100)
	c.opacityOK = false
	press(&c, qt.Key_5, 0)
	if c.state.opacity != 100 {
		t.Fatalf("unsupported: opacity changed to %d", c.state.opacity)
	}
}

func TestShortcutActions(t *testing.T) {
	c := newControls()
	if a := press(&c, qt.Key_C, qt.ControlModifier); a != actCopy {
		t.Errorf("Ctrl+C = %v, want copy", a)
	}
	if a := press(&c, qt.Key_S, qt.ControlModifier|qt.ShiftModifier); a != actSave {
		t.Errorf("Ctrl+S = %v, want save", a)
	}
	if a := press(&c, qt.Key_3, qt.ControlModifier); a != actNone || c.state.opacity != 100 {
		t.Errorf("Ctrl+3 = %v, opacity %d; want no effect", a, c.state.opacity)
	}
}

func TestEscapeClosesMenuThenPin(t *testing.T) {
	c := newControls()
	if a := c.key(ui.NewKey(qt.Key_Escape, 0), true); a != actCloseMenu {
		t.Fatalf("first Esc = %v, want close menu", a)
	}
	if a := press(&c, qt.Key_Escape, 0); a != actClose {
		t.Fatalf("second Esc = %v, want close pin", a)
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

// TestRender draws a pin at 50% and checks the border and image.
func TestRender(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 100))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{R: 0xff, A: 0xff}), image.Point{}, draw.Src)
	state := newModel()
	state.zoomBy(-5) // 50%
	size := state.imageSize(img.Rect.Size()).Add(image.Pt(2*borderDp, 2*borderDp))
	if size != image.Pt(102, 52) {
		t.Fatalf("size %v", size)
	}

	out := ui.Call(func() *image.RGBA {
		q := qt.NewQImage3(size.X, size.Y, qt.QImage__Format_RGBA8888_Premultiplied)
		p := qt.NewQPainter2(q.QPaintDevice)
		drawPin(p, size, ui.QImage(img), state)
		p.End()
		return ui.ImageOf(q)
	})
	at := out.RGBAAt
	if c := at(50, 25); c.R < 0xf0 || c.G > 0x10 {
		t.Errorf("image centre = %v, want red", c)
	}
	bg := ui.NRGBA(ui.QColor(ui.Call(ui.Colors).Bg))
	if edge := at(0, 25); edge.R == bg.R && edge.G == bg.G && edge.B == bg.B {
		t.Errorf("border pixel = %v, want a faint line over the background %v", edge, bg)
	}
}
