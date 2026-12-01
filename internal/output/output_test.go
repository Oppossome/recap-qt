package output

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFilename(t *testing.T) {
	now := time.Date(2026, 11, 28, 15, 4, 5, 0, time.UTC)
	if got := Filename(now, FormatPNG); got != "recap-qt_2026-11-28_15-04-05.png" {
		t.Errorf("png: %s", got)
	}
	if got := Filename(now, FormatJPEG); got != "recap-qt_2026-11-28_15-04-05.jpg" {
		t.Errorf("jpeg: %s", got)
	}
}

func TestFormatFromPath(t *testing.T) {
	for path, want := range map[string]Format{"a.png": FormatPNG, "b.JPG": FormatJPEG, "c.jpeg": FormatJPEG} {
		if got, err := FormatFromPath(path); err != nil || got != want {
			t.Errorf("%s: got %v, %v", path, got, err)
		}
	}
	if _, err := FormatFromPath("x.gif"); err == nil {
		t.Error("gif: expected error")
	}
}

func TestSaveCreatesDirsAndRefusesOverwrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "shot.png")
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	if err := Save(path, img); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	cfg, err := png.DecodeConfig(f)
	if err != nil || cfg.Width != 3 || cfg.Height != 2 {
		t.Fatalf("decoded %+v, %v", cfg, err)
	}
	if err := Save(path, img); err == nil {
		t.Fatal("expected error when file exists")
	}
}

func TestDefaultDirUsesXDGPictures(t *testing.T) {
	t.Setenv("XDG_PICTURES_DIR", "/data/pics")
	got, err := DefaultDir()
	if err != nil || got != filepath.Join("/data/pics", "Screenshots") {
		t.Fatalf("got %q, %v", got, err)
	}
}

func TestParseFormat(t *testing.T) {
	for in, want := range map[string]Format{"png": FormatPNG, "JPG": FormatJPEG, "jpeg": FormatJPEG} {
		if got, err := ParseFormat(in); err != nil || got != want {
			t.Errorf("%s: %v %v", in, got, err)
		}
	}
	if _, err := ParseFormat("webp"); err == nil {
		t.Error("webp: expected error")
	}
}
