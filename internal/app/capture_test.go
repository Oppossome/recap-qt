package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Oppossome/recap-qt/internal/config"
)

func TestCaptureScreenOptionsValidate(t *testing.T) {
	cases := []struct {
		name    string
		opts    CaptureScreenOptions
		wantErr bool
	}{
		{"defaults", CaptureScreenOptions{}, false},
		{"clipboard only", CaptureScreenOptions{NoSave: true, Clipboard: true}, false},
		{"no-save without clipboard", CaptureScreenOptions{NoSave: true}, true},
		{"no-save with output", CaptureScreenOptions{NoSave: true, Clipboard: true, OutputPath: "x.png"}, true},
	}
	for _, c := range cases {
		if err := c.opts.Validate(); (err != nil) != c.wantErr {
			t.Errorf("%s: err = %v, wantErr %v", c.name, err, c.wantErr)
		}
	}
}

func TestCapturePathUsesConfiguredFolderAndFormat(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	cfg := config.Default()
	cfg.SaveDir = "/data/shots"
	cfg.Format = "jpeg"
	got, err := capturePath(cfg, now)
	if want := filepath.Join("/data/shots", "recap-qt_2026-01-02_03-04-05.jpg"); err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}

	t.Setenv("XDG_PICTURES_DIR", "/pics")
	got, err = capturePath(config.Default(), now)
	if want := filepath.Join("/pics", "Screenshots", "recap-qt_2026-01-02_03-04-05.png"); err != nil || got != want {
		t.Fatalf("default folder: got %q, %v; want %q", got, err, want)
	}
}

func TestCommitPlan(t *testing.T) {
	all := config.AfterCapture{Save: true, Copy: true, ShowPopup: true}
	type plan struct{ save, copy, popup bool }
	cases := []struct {
		name   string
		after  config.AfterCapture
		noSave bool
		want   plan
	}{
		{"enter follows settings", all, false, plan{true, true, true}},
		{"--no-save overrides saving", all, true, plan{false, true, true}},
		{"settings without popup", config.AfterCapture{Copy: true}, false, plan{false, true, false}},
	}
	for _, c := range cases {
		s, cp, p := commitPlan(c.after, c.noSave)
		if got := (plan{s, cp, p}); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestHotkeyBindingsFromConfig(t *testing.T) {
	cfg := config.Default()
	cfg.Hotkeys.CaptureScreen = ""
	bs := hotkeyBindings(cfg)
	if len(bs) != 6 || bs[4].ID != "ocr" || !bs[4].Key.IsZero() || bs[0].ID != "capture-area" || bs[0].Key.String() != "Print" || !bs[1].Key.IsZero() ||
		bs[5].ID != "history" || bs[5].Key.String() != "Shift+Super+H" {
		t.Fatalf("bindings = %+v", bs)
	}
}

func TestFileSaverAndDurableCopy(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "recording.mp4")
	if err := os.WriteFile(src, []byte("video"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.SaveDir = filepath.Join(dir, "shots")
	saved, err := fileSaver(cfg)(src)
	if err != nil || filepath.Dir(saved) != cfg.SaveDir || filepath.Ext(saved) != ".mp4" {
		t.Fatalf("saved %q, %v", saved, err)
	}
	if data, _ := os.ReadFile(saved); string(data) != "video" {
		t.Fatalf("content %q", data)
	}

	if got, err := durableCopy(src, saved); err != nil || got != saved {
		t.Fatalf("with saved file: %q, %v", got, err)
	}
	// os.UserCacheDir reads XDG_CACHE_HOME on Unix, LocalAppData on Windows
	// and HOME on macOS; point all of them into the temp folder.
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("LocalAppData", filepath.Join(dir, "cache"))
	t.Setenv("HOME", dir)
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	got, err := durableCopy(src, "")
	if err != nil || filepath.Dir(got) != filepath.Join(cache, "recap-qt", "recordings") || filepath.Ext(got) != ".mp4" {
		t.Fatalf("cache copy: %q, %v", got, err)
	}
}

func TestReplaceFile(t *testing.T) {
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "new.mp4"), filepath.Join(dir, "saved.mp4")
	_ = os.WriteFile(src, []byte("trimmed"), 0o644)
	_ = os.WriteFile(dst, []byte("original"), 0o644)
	if err := replaceFile(src, dst); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(dst); string(data) != "trimmed" {
		t.Fatalf("dst = %q", data)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 2 {
		t.Fatalf("temp file left behind: %v", entries)
	}
}
