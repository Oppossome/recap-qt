package beautify

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"gioui.org/gpu/headless"
	"gioui.org/io/input"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/Oppossome/goshot/internal/beautify"
)

func testUI(t *testing.T) *beautifyUI {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 1600, 900))
	draw.Draw(img, img.Rect, image.NewUniform(color.NRGBA{R: 0xff, A: 0xff}), image.Point{}, draw.Src)
	style := beautify.Style{Background: beautify.Solid{Color: color.NRGBA{B: 0xff, A: 0xff}}, Padding: 200, Aspect: beautify.AspectAuto}
	return newBeautifyUI(context.Background(), img, style, Actions{}, func() {})
}

func frame(b *beautifyUI, r *input.Router, size image.Point) *op.Ops {
	ops := new(op.Ops)
	gtx := layout.Context{Ops: ops, Now: time.Now(), Metric: unit.Metric{PxPerDp: 1, PxPerSp: 1}, Constraints: layout.Exact(size), Source: r.Source()}
	b.layout(gtx)
	r.Frame(ops)
	return ops
}

func TestPreviewRendersDownscaledAndOnlyOnChange(t *testing.T) {
	b := testUI(t)
	var r input.Router
	frame(b, &r, image.Pt(1100, 680))
	if b.smallScale != 1000.0/1600 {
		t.Errorf("preview scale = %v", b.smallScale)
	}
	// 1000x563 preview plus 125px scaled padding on each side.
	if want := image.Pt(1250, 813); b.previewSize != want {
		t.Errorf("preview size = %v, want %v", b.previewSize, want)
	}
	first := b.preview
	frame(b, &r, image.Pt(1100, 680))
	if b.preview != first {
		t.Error("preview re-rendered without a style change")
	}
	b.style.Padding = 0
	frame(b, &r, image.Pt(1100, 680))
	if b.previewSize != image.Pt(1000, 563) {
		t.Errorf("after padding change: %v", b.previewSize)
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

// TestHeadlessRender is a golden-ish check that the window draws the
// preview: blue background around a red screenshot, left of the panel.
func TestHeadlessRender(t *testing.T) {
	size := image.Pt(1100, 680)
	win, err := headless.NewWindow(size.X, size.Y)
	if err != nil {
		t.Skipf("no headless GPU: %v", err)
	}
	defer win.Release()
	b := testUI(t)
	var r input.Router
	ops := frame(b, &r, size)
	if err := win.Frame(ops); err != nil {
		t.Fatal(err)
	}
	out := image.NewRGBA(image.Rectangle{Max: size})
	if err := win.Screenshot(out); err != nil {
		t.Fatal(err)
	}
	previewW := size.X - panelWidthDp
	centre := out.RGBAAt(previewW/2, size.Y/2)
	if centre.R < 0xf0 || centre.B > 0x10 {
		t.Errorf("preview centre = %v, want the red screenshot", centre)
	}
	// The padding: 200px of 2000 is 10% of the preview's width.
	pad := out.RGBAAt(previewW/2-int(0.45*float64(previewW-48)), size.Y/2)
	if pad.B < 0xf0 || pad.R > 0x10 {
		t.Errorf("padding = %v, want the blue background", pad)
	}
	if panel := out.RGBAAt(size.X-5, size.Y/2); panel.R != panelBg.R {
		t.Errorf("panel = %v", panel)
	}
}
