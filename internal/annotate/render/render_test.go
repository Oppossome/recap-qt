package render

import (
	"image"
	"image/color"
	"testing"

	"github.com/Oppossome/recap-qt/internal/annotate"
)

var (
	white = color.RGBA{255, 255, 255, 255}
	red   = color.NRGBA{R: 255, A: 255}
	style = annotate.Style{Color: red, Width: 6}
	blue  = color.NRGBA{B: 255, A: 255}
	// solid is filled and outlined in the same colour.
	solid = annotate.Style{Color: red, Fill: red, Width: 6}
)

func canvas(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return img
}

func renderOne(t *testing.T, base *image.RGBA, s annotate.Shape) *image.RGBA {
	t.Helper()
	out, err := Render(base, annotate.State{}.WithShape(s), Options{})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func isRed(c color.RGBA) bool { return c.R > 240 && c.G < 15 && c.B < 15 }

func TestRenderDoesNotModifyBase(t *testing.T) {
	base := canvas(20, 20, white)
	renderOne(t, base, annotate.Box{K: annotate.KindRect, R: annotate.RectFromPoints(annotate.Pt(2, 2), annotate.Pt(18, 18)), S: solid})
	if base.RGBAAt(10, 10) != white {
		t.Fatal("base image was modified")
	}
}

func TestRectOutline(t *testing.T) {
	out := renderOne(t, canvas(100, 100, white), annotate.Box{K: annotate.KindRect, R: annotate.RectFromPoints(annotate.Pt(20, 20), annotate.Pt(80, 80)), S: style})
	if !isRed(out.RGBAAt(20, 50)) || !isRed(out.RGBAAt(50, 79)) {
		t.Error("stroke pixels should be red")
	}
	if out.RGBAAt(50, 50) != white {
		t.Error("inside of outline should be untouched")
	}
	if out.RGBAAt(10, 10) != white {
		t.Error("outside should be untouched")
	}
}

func TestFilledEllipse(t *testing.T) {
	out := renderOne(t, canvas(100, 100, white), annotate.Box{K: annotate.KindEllipse, R: annotate.RectFromPoints(annotate.Pt(10, 10), annotate.Pt(90, 90)), S: solid})
	if !isRed(out.RGBAAt(50, 50)) {
		t.Error("ellipse centre should be red")
	}
	if out.RGBAAt(12, 12) != white {
		t.Error("corner outside the ellipse should be untouched")
	}
}

func TestPenOverlapsHaveNoHoles(t *testing.T) {
	// A path that doubles back over itself: opposite-winding overlaps would
	// cancel out and leave holes.
	pts := []annotate.Point{annotate.Pt(10, 50), annotate.Pt(90, 50), annotate.Pt(10, 50), annotate.Pt(50, 10), annotate.Pt(50, 90)}
	out := renderOne(t, canvas(100, 100, white), annotate.Stroke{K: annotate.KindPen, Points: pts, S: style})
	for _, p := range []image.Point{{30, 50}, {50, 50}, {70, 50}, {50, 30}, {50, 70}} {
		if !isRed(out.RGBAAt(p.X, p.Y)) {
			t.Errorf("pixel %v = %v, want solid red", p, out.RGBAAt(p.X, p.Y))
		}
	}
}

func TestHighlighterMultiplies(t *testing.T) {
	base := canvas(100, 20, white)
	for x := 50; x < 100; x++ {
		for y := range 20 {
			base.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
		}
	}
	yellow := annotate.Style{Color: color.NRGBA{R: 255, G: 230, A: 255}, Width: 3}
	out := renderOne(t, base, annotate.Stroke{K: annotate.KindHighlighter, Points: []annotate.Point{annotate.Pt(0, 10), annotate.Pt(100, 10)}, S: yellow})
	if got := out.RGBAAt(25, 10); got.R != 255 || got.G != 230 || got.B != 0 {
		t.Errorf("white under highlighter = %v, want yellow", got)
	}
	if got := out.RGBAAt(75, 10); got != (color.RGBA{0, 0, 0, 255}) {
		t.Errorf("black under highlighter = %v, want black", got)
	}
}

func TestArrowHasHeadAtB(t *testing.T) {
	out := renderOne(t, canvas(200, 100, white), annotate.Segment{K: annotate.KindArrow, A: annotate.Pt(10, 50), B: annotate.Pt(190, 50), S: style})
	_, half := annotate.ArrowHead(style)
	// Near the base of the head, where it is wider than the shaft.
	if !isRed(out.RGBAAt(170, 50+int(half/2))) {
		t.Error("arrow head missing")
	}
	if out.RGBAAt(100, 50+int(half/2)) != white {
		t.Error("shaft should be narrower than the head")
	}
	if !isRed(out.RGBAAt(100, 50)) {
		t.Error("shaft missing")
	}
}

func checker(w, h int) *image.RGBA {
	img := canvas(w, h, white)
	for y := range h {
		for x := range w {
			if (x+y)%2 == 0 {
				img.SetRGBA(x, y, color.RGBA{0, 0, 0, 255})
			}
		}
	}
	return img
}

func TestBlurDestroysDetailOnlyInside(t *testing.T) {
	base := checker(100, 100)
	out := renderOne(t, base, annotate.Box{K: annotate.KindBlur, R: annotate.RectFromPoints(annotate.Pt(20, 20), annotate.Pt(80, 80)), S: style})
	a, b := out.RGBAAt(50, 50), out.RGBAAt(51, 50)
	if diff := int(a.R) - int(b.R); diff > 10 || diff < -10 {
		t.Errorf("blurred neighbours differ too much: %v vs %v", a, b)
	}
	if out.RGBAAt(5, 5) != base.RGBAAt(5, 5) || out.RGBAAt(6, 5) != base.RGBAAt(6, 5) {
		t.Error("pixels outside the blur region changed")
	}
}

func TestPixelateMakesUniformBlocks(t *testing.T) {
	r := image.Rect(0, 0, 96, 96)
	out := renderOne(t, checker(96, 96), annotate.Box{K: annotate.KindPixelate, R: annotate.RectFromImage(r), S: style})
	block := pixelBlock(r)
	first := out.RGBAAt(0, 0)
	for y := range block {
		for x := range block {
			if out.RGBAAt(x, y) != first {
				t.Fatalf("block not uniform at (%d,%d)", x, y)
			}
		}
	}
}

func TestTextStaysInsideBounds(t *testing.T) {
	txt := annotate.Text{Pos: annotate.Pt(20, 20), Text: "Hello\nWorld gy", S: annotate.Style{Color: color.NRGBA{R: 255, G: 255, B: 255, A: 255}, Fill: red, Width: 24}}
	out := renderOne(t, canvas(300, 200, white), txt)
	bounds := txt.Bounds().Image()
	changedInside := 0
	for y := range 200 {
		for x := range 300 {
			if out.RGBAAt(x, y) == white {
				continue
			}
			if !(image.Point{x, y}).In(bounds.Inset(-1)) {
				t.Fatalf("pixel (%d,%d) drawn outside text bounds %v", x, y, bounds)
			}
			changedInside++
		}
	}
	if changedInside == 0 {
		t.Fatal("no text drawn")
	}
	// The box is the red fill and the glyphs the white foreground.
	foundWhiteInBox := false
	for y := bounds.Min.Y + 2; y < bounds.Max.Y-2 && !foundWhiteInBox; y++ {
		for x := bounds.Min.X + 2; x < bounds.Max.X-2; x++ {
			if c := out.RGBAAt(x, y); c.R > 240 && c.G > 240 {
				foundWhiteInBox = true
				break
			}
		}
	}
	if !foundWhiteInBox {
		t.Error("expected contrasting glyph pixels inside the background")
	}
}

func TestCounterDrawsBadgeWithNumber(t *testing.T) {
	c := annotate.Counter{Center: annotate.Pt(50, 50), N: 7, S: style}
	out := renderOne(t, canvas(100, 100, white), c)
	r := int(annotate.CounterRadius(style))
	if !isRed(out.RGBAAt(50-r+3, 50)) {
		t.Error("badge edge should be red")
	}
	glyph := false
	for y := 50 - r/2; y < 50+r/2; y++ {
		for x := 50 - r/2; x < 50+r/2; x++ {
			if c := out.RGBAAt(x, y); c.G > 200 {
				glyph = true
			}
		}
	}
	if !glyph {
		t.Error("number glyph not drawn")
	}
}

func TestCropAndHide(t *testing.T) {
	crop := annotate.RectFromPoints(annotate.Pt(10, 20), annotate.Pt(60, 50))
	st := annotate.State{}.WithShape(annotate.Box{K: annotate.KindRect, R: annotate.RectFromPoints(annotate.Pt(0, 0), annotate.Pt(100, 100)), S: solid}).WithCrop(&crop)
	out, err := Render(canvas(100, 100, white), st, Options{ApplyCrop: true, Hide: map[int]bool{0: true}})
	if err != nil {
		t.Fatal(err)
	}
	if out.Rect != image.Rect(0, 0, 50, 30) {
		t.Fatalf("cropped size = %v", out.Rect)
	}
	if out.RGBAAt(5, 5) != white {
		t.Fatal("hidden shape was drawn")
	}
	outside := annotate.RectFromPoints(annotate.Pt(200, 200), annotate.Pt(300, 300))
	if _, err := Render(canvas(100, 100, white), st.WithCrop(&outside), Options{ApplyCrop: true}); err == nil {
		t.Fatal("crop outside image should fail")
	}
}

func isBlue(c color.RGBA) bool { return c.B > 240 && c.R < 15 && c.G < 15 }

func TestBoxFillAndOutlineColours(t *testing.T) {
	st := annotate.Style{Color: red, Fill: blue, Width: 6}
	for _, k := range []annotate.Kind{annotate.KindRect, annotate.KindEllipse} {
		out := renderOne(t, canvas(100, 100, white), annotate.Box{K: k, R: annotate.RectFromPoints(annotate.Pt(10, 10), annotate.Pt(90, 90)), S: st})
		if !isBlue(out.RGBAAt(50, 50)) {
			t.Errorf("%s: centre = %v, want fill", k, out.RGBAAt(50, 50))
		}
		if !isRed(out.RGBAAt(50, 10)) {
			t.Errorf("%s: edge = %v, want outline", k, out.RGBAAt(50, 10))
		}
	}
}

func TestTextWithoutFillUsesForegroundAndNoBox(t *testing.T) {
	txt := annotate.Text{Pos: annotate.Pt(20, 20), Text: "Hello", S: annotate.Style{Color: red, Width: 24}}
	out := renderOne(t, canvas(200, 100, white), txt)
	b := txt.Bounds().Image()
	if out.RGBAAt(b.Min.X+1, b.Min.Y+1) != white {
		t.Error("no box should be drawn without a fill")
	}
	reds := 0
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if isRed(out.RGBAAt(x, y)) {
				reds++
			}
		}
	}
	if reds == 0 {
		t.Error("glyphs should be drawn in the foreground colour")
	}
}

func TestCounterWithFillHasRingAndColouredNumber(t *testing.T) {
	st := annotate.Style{Color: red, Fill: blue, Width: 6}
	c := annotate.Counter{Center: annotate.Pt(50, 50), N: 4, S: st}
	out := renderOne(t, canvas(100, 100, white), c)
	r := annotate.CounterRadius(st)
	if !isRed(out.RGBAAt(50-int(r)+1, 50)) {
		t.Errorf("ring = %v, want foreground", out.RGBAAt(50-int(r)+1, 50))
	}
	if !isBlue(out.RGBAAt(50-int(r*0.6), 50)) {
		t.Errorf("badge = %v, want fill", out.RGBAAt(50-int(r*0.6), 50))
	}
	number := false
	for y := 50 - int(r/2); y < 50+int(r/2); y++ {
		for x := 50 - int(r/2); x < 50+int(r/2); x++ {
			if isRed(out.RGBAAt(x, y)) {
				number = true
			}
		}
	}
	if !number {
		t.Error("number should be drawn in the foreground colour")
	}
}
