package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestResolveOutputPath(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	got, err := resolveOutputPath("rel/shot.png", now)
	if err != nil || !filepath.IsAbs(got) || !strings.HasSuffix(got, filepath.Join("rel", "shot.png")) {
		t.Fatalf("explicit path: %q, %v", got, err)
	}

	t.Setenv("XDG_PICTURES_DIR", "/pics")
	got, err = resolveOutputPath("", now)
	if want := filepath.Join("/pics", "Screenshots", "goshot_2026-01-02_03-04-05.png"); err != nil || got != want {
		t.Fatalf("default path: %q, %v; want %q", got, err, want)
	}
}
