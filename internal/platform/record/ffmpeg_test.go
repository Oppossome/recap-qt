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
	args := gdiArgs(Settings{Region: image.Rect(-1920, 0, 0, 1080), FPS: 24}, "", `C:\seg.mkv`)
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

func TestX11ArgsAudio(t *testing.T) {
	region := image.Rect(0, 0, 640, 480)
	cases := []struct {
		name  string
		audio Audio
		want  [][]string
		not   []string
	}{
		{"none", Audio{}, nil, []string{"pulse", "-c:a", "-map"}},
		{"system", Audio{System: true}, [][]string{
			{"-f", "pulse", "-i", "@DEFAULT_MONITOR@"},
			{"-map", "0:v", "-map", "1:a", "-c:a", "aac"},
		}, []string{"amix", "default"}},
		{"mic", Audio{Mic: true}, [][]string{
			{"-f", "pulse", "-i", "default"},
			{"-map", "0:v", "-map", "1:a"},
		}, []string{"@DEFAULT_MONITOR@"}},
		{"both", Audio{System: true, Mic: true}, [][]string{
			{"-f", "pulse", "-i", "@DEFAULT_MONITOR@"},
			{"-f", "pulse", "-i", "default"},
			{"-filter_complex", "[1:a][2:a]amix=inputs=2:duration=longest[a]", "-map", "0:v", "-map", "[a]"},
		}, nil},
	}
	for _, c := range cases {
		args := x11Args(":0", Settings{Region: region, FPS: 30, Audio: c.audio}, "/tmp/seg.mkv")
		for _, w := range c.want {
			if !containsRun(args, w) {
				t.Errorf("%s: args %v missing %v", c.name, args, w)
			}
		}
		for _, n := range c.not {
			if slices.Contains(args, n) || slices.ContainsFunc(args, func(a string) bool { return strings.Contains(a, n) }) {
				t.Errorf("%s: args %v should not contain %q", c.name, args, n)
			}
		}
		if args[len(args)-1] != "/tmp/seg.mkv" {
			t.Errorf("%s: output must be last: %v", c.name, args)
		}
	}
}

func TestGDIArgsMic(t *testing.T) {
	args := gdiArgs(Settings{Region: image.Rect(0, 0, 640, 480), FPS: 30}, "Microphone (USB)", `C:\seg.mkv`)
	for _, w := range [][]string{
		{"-f", "dshow", "-i", "audio=Microphone (USB)"},
		{"-map", "0:v", "-map", "1:a", "-c:a", "aac"},
	} {
		if !containsRun(args, w) {
			t.Errorf("args %v missing %v", args, w)
		}
	}
}

func TestParseDShowAudioDevices(t *testing.T) {
	current := `[dshow @ 0000020] "Integrated Camera" (video)
[dshow @ 0000020]   Alternative name "@device_pnp_\\?\usb#vid"
[dshow @ 0000020] "Microphone Array (Realtek(R) Audio)" (audio)
[dshow @ 0000020]   Alternative name "@device_cm_{33D9A762}\wave_{A1B2}"
[dshow @ 0000020] "Headset Mic (USB)" (audio)
dummy: Immediate exit requested
`
	older := `[dshow @ 01] DirectShow video devices (some may be both video and audio devices)
[dshow @ 01]  "Integrated Camera"
[dshow @ 01]     Alternative name "@device_pnp_x"
[dshow @ 01] DirectShow audio devices
[dshow @ 01]  "Microphone (Realtek)"
[dshow @ 01]     Alternative name "@device_cm_y"
`
	if got, want := parseDShowAudioDevices(current), []string{"Microphone Array (Realtek(R) Audio)", "Headset Mic (USB)"}; !slices.Equal(got, want) {
		t.Errorf("current format: got %q, want %q", got, want)
	}
	if got, want := parseDShowAudioDevices(older), []string{"Microphone (Realtek)"}; !slices.Equal(got, want) {
		t.Errorf("older format: got %q, want %q", got, want)
	}
	if got := parseDShowAudioDevices("no devices"); len(got) != 0 {
		t.Errorf("got %q, want none", got)
	}
}
