package app

import (
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadImageFile(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "shot.png")
	f, err := os.Create(pngPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, image.NewRGBA(image.Rect(5, 5, 25, 15))); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	img, err := LoadImageFile(pngPath)
	if err != nil || img.Rect != image.Rect(0, 0, 20, 10) {
		t.Fatalf("png: %v, %v", img, err)
	}

	gifPath := filepath.Join(dir, "anim.gif")
	g, _ := os.Create(gifPath)
	_ = gif.Encode(g, image.NewPaletted(image.Rect(0, 0, 2, 2), []color.Color{color.Black}), nil)
	_ = g.Close()
	if err := CheckImageFile(gifPath); err == nil || !strings.Contains(err.Error(), "only PNG and JPEG") {
		t.Errorf("gif: %v", err)
	}
	if err := CheckImageFile(filepath.Join(dir, "missing.png")); err == nil {
		t.Error("missing file: expected error")
	}
	txt := filepath.Join(dir, "notes.png")
	_ = os.WriteFile(txt, []byte("hello"), 0o644)
	if err := CheckImageFile(txt); err == nil {
		t.Error("text file: expected error")
	}
}
