package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFreePath(t *testing.T) {
	dir := t.TempDir()
	if got, want := freePath(dir, "shot.png"), filepath.Join(dir, "shot.png"); got != want {
		t.Fatalf("free name: %s, want %s", got, want)
	}
	for _, name := range []string{"shot.png", "shot-2.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := freePath(dir, "shot.png"), filepath.Join(dir, "shot-3.png"); got != want {
		t.Errorf("taken name: %s, want %s", got, want)
	}
}

func TestRemoveOlder(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old, fresh := filepath.Join(dir, "old.png"), filepath.Join(dir, "fresh.png")
	for _, p := range []string{old, fresh} {
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chtimes(old, now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	removeOlder(dir, now.Add(-dragCacheMaxAge))
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old file kept: %v", err)
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Errorf("fresh file removed: %v", err)
	}
}
