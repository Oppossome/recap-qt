package record

import (
	"image"
	"slices"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestCropForSameScale(t *testing.T) {
	got := cropFor(image.Rect(100, 50, 740, 530), image.Rect(0, 0, 1920, 1080), image.Pt(1920, 1080))
	want := cropBox{Left: 100, Top: 50, Right: 1920 - 740, Bottom: 1080 - 530}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCropForScaledStream(t *testing.T) {
	// Screenshot in physical pixels (2x), stream in logical pixels.
	got := cropFor(image.Rect(200, 100, 1480, 1060), image.Rect(0, 0, 3840, 2160), image.Pt(1920, 1080))
	want := cropBox{Left: 100, Top: 50, Right: 1920 - 740, Bottom: 1080 - 530}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestCropForKeepsEvenSizeAndClamps(t *testing.T) {
	c := cropFor(image.Rect(-10, 0, 101, 51), image.Rect(0, 0, 200, 100), image.Pt(200, 100))
	w, h := 200-c.Left-c.Right, 100-c.Top-c.Bottom
	if c.Left < 0 || w%2 != 0 || h%2 != 0 || w <= 0 || h <= 0 {
		t.Fatalf("crop %+v gives %dx%d", c, w, h)
	}
}

func TestGstArgs(t *testing.T) {
	args := gstArgs(42, cropBox{1, 2, 3, 4}, 30, Audio{}, "/tmp/seg.mkv")
	for _, want := range [][]string{
		{"pipewiresrc", "fd=3", "path=42"},
		{"videocrop", "left=1", "top=2", "right=3", "bottom=4"},
		{"filesink", "location=/tmp/seg.mkv"},
	} {
		if !containsRun(args, want) {
			t.Errorf("args %v missing %v", args, want)
		}
	}
	if slices.Contains(args, "pulsesrc") {
		t.Error("no audio was requested")
	}
	if args[0] != "-e" {
		t.Error("-e is needed so SIGINT finishes the file")
	}
}

func TestParseStreams(t *testing.T) {
	type stream struct {
		Node  uint32
		Props map[string]dbus.Variant
	}
	v := dbus.MakeVariant([]stream{{Node: 57, Props: map[string]dbus.Variant{
		"size": dbus.MakeVariant(struct{ W, H int32 }{2880, 1920}),
	}}})
	node, size, err := parseStreams(v)
	if err != nil || node != 57 || size != image.Pt(2880, 1920) {
		t.Fatalf("node %d size %v err %v", node, size, err)
	}
	if _, _, err := parseStreams(dbus.MakeVariant([]stream{})); err == nil {
		t.Fatal("empty streams: expected error")
	}
}

func TestGstArgsAudio(t *testing.T) {
	one := gstArgs(42, cropBox{}, 30, Audio{Mic: true}, "/tmp/seg.mkv")
	for _, want := range [][]string{
		{"matroskamux", "name=mux"},
		{"h264parse", "!", "queue", "!", "mux."},
		{"pulsesrc", "device=default", "!", "audioconvert", "!", "audioresample", "!", "opusenc", "!", "queue", "!", "mux."},
	} {
		if !containsRun(one, want) {
			t.Errorf("mic: args %v missing %v", one, want)
		}
	}
	if slices.Contains(one, "audiomixer") {
		t.Error("one source needs no mixer")
	}

	both := gstArgs(42, cropBox{}, 30, Audio{System: true, Mic: true}, "/tmp/seg.mkv")
	for _, want := range [][]string{
		{"audiomixer", "name=amix", "!", "audioconvert", "!", "audioresample", "!", "opusenc", "!", "queue", "!", "mux."},
		{"pulsesrc", "device=@DEFAULT_MONITOR@", "!", "audioconvert", "!", "audioresample", "!", "queue", "!", "amix."},
		{"pulsesrc", "device=default", "!", "audioconvert", "!", "audioresample", "!", "queue", "!", "amix."},
	} {
		if !containsRun(both, want) {
			t.Errorf("both: args %v missing %v", both, want)
		}
	}
}
