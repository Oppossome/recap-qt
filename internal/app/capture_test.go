package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/overlay"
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
	if want := filepath.Join("/data/shots", "goshot_2026-01-02_03-04-05.jpg"); err != nil || got != want {
		t.Fatalf("got %q, %v; want %q", got, err, want)
	}

	t.Setenv("XDG_PICTURES_DIR", "/pics")
	got, err = capturePath(config.Default(), now)
	if want := filepath.Join("/pics", "Screenshots", "goshot_2026-01-02_03-04-05.png"); err != nil || got != want {
		t.Fatalf("default folder: got %q, %v; want %q", got, err, want)
	}
}

func TestCommitPlan(t *testing.T) {
	all := config.AfterCapture{Save: true, Copy: true, ShowPopup: true}
	type plan struct{ save, copy, popup bool }
	cases := []struct {
		name   string
		action overlay.Action
		after  config.AfterCapture
		noSave bool
		want   plan
	}{
		{"enter follows settings", overlay.Commit, all, false, plan{true, true, true}},
		{"--no-save overrides saving", overlay.Commit, all, true, plan{false, true, true}},
		{"settings without popup", overlay.Commit, config.AfterCapture{Copy: true}, false, plan{false, true, false}},
		{"ctrl+c copies only", overlay.CopyOnly, all, false, plan{false, true, false}},
		{"ctrl+s saves only, even with --no-save", overlay.SaveOnly, all, true, plan{true, false, false}},
	}
	for _, c := range cases {
		s, cp, p := commitPlan(c.action, c.after, c.noSave)
		if got := (plan{s, cp, p}); got != c.want {
			t.Errorf("%s: got %+v, want %+v", c.name, got, c.want)
		}
	}
}

func TestHotkeyBindingsFromConfig(t *testing.T) {
	cfg := config.Default()
	cfg.Hotkeys.CaptureScreen = ""
	bs := hotkeyBindings(cfg)
	if len(bs) != 2 || bs[0].ID != "capture-area" || bs[0].Key.String() != "Print" || !bs[1].Key.IsZero() {
		t.Fatalf("bindings = %+v", bs)
	}
}
