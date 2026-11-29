package beautify

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"github.com/Oppossome/goshot/internal/beautify"
	"github.com/Oppossome/goshot/internal/gui/ui"
	"github.com/Oppossome/goshot/internal/gui/ui/uitest"
)

func testUI(t *testing.T) *beautifyUI {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{R: 0xff, A: 0xff}), image.Point{}, draw.Src)
	style := beautify.Style{Background: beautify.Solid{Color: color.NRGBA{B: 0xff, A: 0xff}}, Padding: 200, Aspect: beautify.AspectAuto}
	return newBeautifyUI(context.Background(), img, style, Actions{})
}

func TestPreviewRendersDownscaledAndOnlyOnChange(t *testing.T) {
	b := testUI(t)
	b.refreshPreview()
	if b.smallScale != 1000.0/1600 {
		t.Errorf("preview scale = %v", b.smallScale)
	}
	// 1000x563 preview plus 125px scaled padding on each side.
	if want := image.Pt(1250, 813); b.preview.Rect.Size() != want {
		t.Errorf("preview size = %v, want %v", b.preview.Rect.Size(), want)
	}
	first := b.preview
	b.refreshPreview()
	if b.preview != first {
		t.Error("preview re-rendered without a style change")
	}
	b.style.Padding = 0
	b.refreshPreview()
	if b.preview.Rect.Size() != image.Pt(1000, 563) {
		t.Errorf("after padding change: %v", b.preview.Rect.Size())
	}
}

func TestDoneRendersFullSize(t *testing.T) {
	b := testUI(t)
	if !b.finish() {
		t.Fatal(b.errText)
	}
	if got := b.result.Rect.Size(); got != image.Pt(2000, 1300) {
		t.Errorf("result size = %v", got)
	}
}

func TestCustomColourIsOpaque(t *testing.T) {
	b := testUI(t)
	b.toggleCustom()
	if !b.pickerOpen {
		t.Fatal("custom swatch did not open the picker")
	}
	b.customColor.C = color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0x40}
	b.customChanged()
	if got := b.style.Background; got != (beautify.Solid{Color: color.NRGBA{R: 0x10, G: 0x20, B: 0x30, A: 0xff}}) {
		t.Errorf("background = %v", got)
	}
	b.setPreset(0)
	if b.pickerOpen || b.style.Background.String() != beautify.Presets[0].Background.String() {
		t.Errorf("preset: picker %v background %v", b.pickerOpen, b.style.Background)
	}
}

func TestShadowSliderTurnsOff(t *testing.T) {
	b := testUI(t)
	b.setShadow(32)
	if b.style.Shadow.Blur != 32 || b.style.Shadow.OffsetY != 12 {
		t.Errorf("shadow = %+v", b.style.Shadow)
	}
	b.setShadow(0)
	if !b.style.Shadow.IsZero() {
		t.Errorf("shadow 0 = %+v, want off", b.style.Shadow)
	}
}

func TestWindowKeys(t *testing.T) {
	for _, tc := range []struct {
		keyval uint
		mods   gdk.ModifierType
		want   keyAction
	}{
		{gdk.KEY_Escape, 0, keyEscape},
		{gdk.KEY_Return, 0, keyDone},
		{gdk.KEY_c, gdk.ControlMask, keyCopy},
		{gdk.KEY_s, gdk.ControlMask, keySave},
		{gdk.KEY_c, 0, keyNone},
	} {
		if got := windowKey(ui.NewKey(tc.keyval, tc.mods)); got != tc.want {
			t.Errorf("%s: %v, want %v", gdk.KeyvalName(tc.keyval), got, tc.want)
		}
	}
}

// TestRender is a golden-ish check that the preview draws: blue
// background around a red screenshot.
func TestRender(t *testing.T) {
	size := image.Pt(800, 680)
	s := cairo.CreateImageSurface(cairo.FormatARGB32, size.X, size.Y)
	b := testUI(t)
	b.drawPreview(cairo.Create(s), size)
	s.Flush()
	at := uitest.SurfaceImage(s).RGBAAt
	if c := at(size.X/2, size.Y/2); c.R < 0xf0 || c.B > 0x10 {
		t.Errorf("preview centre = %v, want the red screenshot", c)
	}
	// The padding: 200px of 2000 is 10% of the preview's width.
	if c := at(size.X/2-int(0.45*float64(size.X-2*previewPadDp)), size.Y/2); c.B < 0xf0 || c.R > 0x10 {
		t.Errorf("padding = %v, want the blue background", c)
	}
	bg := ui.Colors().Base
	if c := at(2, 2); c.R != bg.R || c.B != bg.B {
		t.Errorf("margin = %v, want the window background", c)
	}
}
