package ocr

import (
	"context"
	"image"
	"image/color"
	"image/draw"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/Oppossome/recap-qt/internal/annotate"
	"github.com/Oppossome/recap-qt/internal/annotate/render"
)

func TestParseTSVFixture(t *testing.T) {
	f, err := os.Open("testdata/two-blocks.tsv")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	res, err := ParseTSV(f)
	if err != nil {
		t.Fatal(err)
	}
	want := "Größe des Fensters\nnaive café\n\nSecond paragraph here"
	if got := res.Text(); got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
	if len(res.Blocks) != 2 || len(res.Blocks[0].Paragraphs[0].Lines) != 2 {
		t.Fatalf("structure: %+v", res)
	}
	w := res.Blocks[0].Paragraphs[0].Lines[0].Words[0]
	if w.Box != image.Rect(29, 33, 109, 55) || w.Confidence < 90 {
		t.Errorf("first word: %+v", w)
	}
}

func TestParseTSVStructuralRowsAndBlankWords(t *testing.T) {
	in := strings.Join([]string{
		strings.Join(tsvColumns, "\t"),
		"1\t1\t0\t0\t0\t0\t0\t0\t100\t100\t-1\t",
		"2\t1\t1\t0\t0\t0\t0\t0\t100\t100\t-1\t",
		"3\t1\t1\t1\t0\t0\t0\t0\t100\t100\t-1\t",
		"4\t1\t1\t1\t1\t0\t0\t0\t100\t10\t-1\t",
		"5\t1\t1\t1\t1\t1\t0\t0\t10\t10\t95\tHello",
		"5\t1\t1\t1\t1\t2\t0\t0\t10\t10\t-1\t ",
		"5\t1\t1\t1\t1\t3\t20\t0\t10\t10\t90\tworld",
		"3\t1\t1\t2\t0\t0\t0\t50\t100\t10\t-1\t",
		"4\t1\t1\t2\t1\t0\t0\t50\t100\t10\t-1\t",
		"5\t1\t1\t2\t1\t1\t0\t50\t10\t10\t80\t→ ünïcode",
	}, "\n") + "\n"
	res, err := ParseTSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := res.Text(), "Hello world\n\n→ ünïcode"; got != want {
		t.Errorf("Text() = %q, want %q", got, want)
	}
}

func TestParseTSVEmptyAndBadHeader(t *testing.T) {
	if res, err := ParseTSV(strings.NewReader("")); err != nil || res.Text() != "" {
		t.Errorf("empty: %q, %v", res.Text(), err)
	}
	if _, err := ParseTSV(strings.NewReader("Error opening data file\n")); err == nil {
		t.Error("bad header: expected error")
	}
}

func TestPreprocessUpscalesSmallImages(t *testing.T) {
	g, scale := Preprocess(solid(image.Rect(10, 10, 310, 210), color.White))
	if scale != 2 || g.Rect != image.Rect(0, 0, 600, 400) {
		t.Errorf("small: scale %d, rect %v", scale, g.Rect)
	}
	g, scale = Preprocess(solid(image.Rect(0, 0, 50, 1200), color.White))
	if scale != 1 || g.Rect != image.Rect(0, 0, 50, 1200) {
		t.Errorf("large: scale %d, rect %v", scale, g.Rect)
	}
}

func TestPreprocessInvertsDarkImages(t *testing.T) {
	light := solid(image.Rect(0, 0, 40, 40), color.RGBA{0xf0, 0xf0, 0xf0, 0xff})
	light.Set(5, 5, color.Black) // dark text on light
	g, _ := Preprocess(light)
	if v := g.GrayAt(20, 20).Y; v < 0xe0 {
		t.Errorf("light background changed: %d", v)
	}

	dark := solid(image.Rect(0, 0, 40, 40), color.RGBA{0x1e, 0x1e, 0x1e, 0xff})
	g, _ = Preprocess(dark)
	if v := g.GrayAt(20, 20).Y; v < 0xe0 {
		t.Errorf("dark background not inverted: %d", v)
	}
}

func TestCheckLanguages(t *testing.T) {
	installed := []string{"eng", "osd"}
	if err := CheckLanguages([]string{"eng"}, installed); err != nil {
		t.Errorf("eng: %v", err)
	}
	err := CheckLanguages([]string{"eng", "deu"}, installed)
	if err == nil {
		t.Fatal("deu: expected error")
	}
	if want := "OCR language deu is not installed for tesseract (installed: eng, osd)"; err.Error() != want {
		t.Errorf("message = %q, want %q", err, want)
	}
	if CheckLanguages(nil, installed) == nil {
		t.Error("no languages: expected error")
	}
}

func TestParseLanguages(t *testing.T) {
	out := "List of available languages in \"/usr/share/tessdata/\" (3):\neng\nosd\ndeu\n"
	if got := strings.Join(parseLanguages(out), ","); got != "eng,osd,deu" {
		t.Errorf("got %s", got)
	}
}

func TestRecognizeRenderedText(t *testing.T) {
	if _, err := exec.LookPath("tesseract"); err != nil {
		t.Skip("tesseract not on PATH")
	}
	for _, tc := range []struct {
		name   string
		bg, fg color.NRGBA
	}{
		{"light", color.NRGBA{0xff, 0xff, 0xff, 0xff}, color.NRGBA{0x20, 0x20, 0x20, 0xff}},
		{"dark", color.NRGBA{0x1e, 0x1f, 0x22, 0xff}, color.NRGBA{0xe8, 0xe8, 0xe8, 0xff}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := solid(image.Rect(0, 0, 520, 120), tc.bg)
			st := annotate.State{Shapes: []annotate.Shape{
				annotate.Text{Pos: annotate.Pt(16, 16), Text: "Hello recap-qt\nquick brown fox", S: annotate.Style{Color: tc.fg, Width: 18}},
			}}
			img, err := render.Render(base, st, render.Options{})
			if err != nil {
				t.Fatal(err)
			}
			res, err := Recognize(context.Background(), img, Options{Languages: []string{"eng"}})
			if err != nil {
				t.Fatal(err)
			}
			if got := res.Text(); got != "Hello recap-qt\nquick brown fox" {
				t.Errorf("Text() = %q", got)
			}
			if b := res.Blocks[0].Box; !b.In(img.Rect) || b.Dx() > 400 {
				t.Errorf("block box %v not mapped back to the source image", b)
			}
		})
	}
}

func solid(r image.Rectangle, c color.Color) *image.RGBA {
	img := image.NewRGBA(r)
	draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
	return img
}
