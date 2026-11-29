package record

import (
	"image"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestX11Args(t *testing.T) {
	args := x11Args(":0", Settings{Region: image.Rect(100, 50, 740, 530), FPS: 30, Cursor: true}, "/tmp/seg.mkv")
	want := []string{"-f", "x11grab", "-framerate", "30", "-draw_mouse", "1", "-video_size", "640x480", "-i", ":0+100,50"}
	if !containsRun(args, want) {
		t.Fatalf("args %v missing %v", args, want)
	}
	if args[len(args)-1] != "/tmp/seg.mkv" || !slices.Contains(args, "libx264") {
		t.Fatalf("output args: %v", args)
	}
}

func TestGDIArgs(t *testing.T) {
	args := gdiArgs(Settings{Region: image.Rect(-1920, 0, 0, 1080), FPS: 24}, `C:\seg.mkv`)
	want := []string{"-f", "gdigrab", "-framerate", "24", "-draw_mouse", "0", "-offset_x", "-1920", "-offset_y", "0", "-video_size", "1920x1080", "-i", "desktop"}
	if !containsRun(args, want) {
		t.Fatalf("args %v missing %v", args, want)
	}
}

func TestConcatListQuotes(t *testing.T) {
	got := concatList([]Piece{{Path: "/tmp/a.mkv", Duration: 1500 * time.Millisecond}, {Path: "/tmp/it's.mkv"}})
	want := "ffconcat version 1.0\nfile '/tmp/a.mkv'\noutpoint 1.500\nfile '/tmp/it'\\''s.mkv'\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestGIFFilter(t *testing.T) {
	f := gifFilter(15, 960)
	for _, part := range []string{"fps=15", "min(960,iw)", "palettegen", "paletteuse"} {
		if !strings.Contains(f, part) {
			t.Errorf("filter %q missing %q", f, part)
		}
	}
}

func TestRequireTools(t *testing.T) {
	if err := RequireTools("sh"); err != nil {
		t.Fatal(err)
	}
	if err := RequireTools("sh", "definitely-not-a-real-program"); err == nil || !strings.Contains(err.Error(), "definitely-not-a-real-program") {
		t.Fatalf("err = %v", err)
	}
}

// containsRun reports whether want appears in args as a contiguous run.
func containsRun(args, want []string) bool {
	for i := 0; i+len(want) <= len(args); i++ {
		if slices.Equal(args[i:i+len(want)], want) {
			return true
		}
	}
	return false
}
