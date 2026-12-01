package app

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/Oppossome/recap-qt/internal/beautify"
	"github.com/Oppossome/recap-qt/internal/config"
)

func TestReplaceImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "shot.png")
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{R: 9, A: 255})
	if err := replaceImage(path, img); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	got, err := png.Decode(f)
	if err != nil || got.Bounds() != img.Rect {
		t.Fatalf("decoded %v, %v", got, err)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("leftover files: %v", entries)
	}
}

func TestStoreBeautifyStyleKeepsOtherSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	cfg := config.Default()
	cfg.Format = "jpeg"
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	style := beautify.Style{Background: beautify.Solid{Color: color.NRGBA{R: 0x11, G: 0x22, B: 0x33, A: 0xff}}, Padding: 8, Aspect: beautify.Aspect1x1}
	if err := storeBeautify(path, style, false); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	want := config.Beautify{Enabled: false, Background: "solid:#112233", Padding: 8, Aspect: "1:1"}
	if got.Beautify != want || got.Format != "jpeg" {
		t.Errorf("stored %+v, format %s", got.Beautify, got.Format)
	}
}

func TestAutoBeautifyLimitsRadiusOnSmallCaptures(t *testing.T) {
	cfg := config.Default() // radius 12
	out, err := autoBeautify(image.NewRGBA(image.Rect(0, 0, 10, 10)), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if out.Rect.Dx() != 10+2*64 {
		t.Errorf("size %v", out.Rect)
	}
}
