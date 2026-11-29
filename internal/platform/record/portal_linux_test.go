package record

import (
	"image"
	"io"
	"slices"
	"strings"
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

func TestParseCapsSize(t *testing.T) {
	const pad = "/GstPipeline:pipeline0/GstPipeWireSrc:pipewiresrc0.GstPad:src: caps = "
	for line, want := range map[string]image.Point{
		pad + "video/x-raw, format=(string)BGRx, width=(int)2880, height=(int)1920, framerate=(fraction)0/1": image.Pt(2880, 1920),
		pad + "video/x-raw(memory:DMABuf), width=(int)2880, drm-format=(string)XR24:0x0, height=(int)1920":   image.Pt(2880, 1920),
	} {
		if got, ok := parseCapsSize(line); !ok || got != want {
			t.Errorf("parseCapsSize(%q) = %v, %v; want %v", line, got, ok, want)
		}
	}
	for _, line := range []string{
		pad + "video/x-raw, format=(string){ BGRx, RGBx }, width=(int)[ 1, 16384 ], height=(int)[ 1, 16384 ]",
		"ERROR: could not link",
		"New clock: width=(int)2880, height=(int)1920", // not a caps line
	} {
		if got, ok := parseCapsSize(line); ok {
			t.Errorf("parseCapsSize(%q) = %v, want no size", line, got)
		}
	}
}

func TestCropForFractionalScaleIsEven(t *testing.T) {
	// 1.7x: a 2880x1920 panel, cropped against the frames' own size.
	screen := image.Rect(0, 0, 2880, 1920)
	frames := image.Pt(2880, 1920)
	c := cropFor(image.Rect(341, 217, 1903, 1101), screen, frames)
	w, h := frames.X-c.Left-c.Right, frames.Y-c.Top-c.Bottom
	if w%2 != 0 || h%2 != 0 || c.Left != 341 || c.Top != 217 {
		t.Fatalf("crop %+v gives %dx%d at (%d,%d)", c, w, h, c.Left, c.Top)
	}
}

func TestScanCapsSizeStopsAtFirstSize(t *testing.T) {
	// The reader never ends after the size line, like a gst-launch that
	// keeps running; scanning must return without reading further.
	pr, pw := io.Pipe()
	go func() {
		_, _ = io.WriteString(pw, "Setting pipeline to PAUSED ...\n"+
			"/GstPipeline:pipeline0/GstPipeWireSrc:pipewiresrc0.GstPad:src: caps = video/x-raw, width=(int)2880, height=(int)1920\n")
	}()
	size, _, ok := scanCapsSize(pr)
	if !ok || size != image.Pt(2880, 1920) {
		t.Fatalf("scanCapsSize = %v, %v; want (2880,1920)", size, ok)
	}
	_ = pw.Close()

	_, detail, ok := scanCapsSize(strings.NewReader("Setting pipeline to PAUSED ...\n" +
		"ERROR: from element pipewiresrc0: no more input formats\nAdditional debug info:\nSetting pipeline to NULL ...\n\n"))
	if ok || detail != "ERROR: from element pipewiresrc0: no more input formats" {
		t.Errorf("scanCapsSize with an error = %v, detail %q; want the ERROR line", ok, detail)
	}
	_, detail, _ = scanCapsSize(strings.NewReader("Setting pipeline to PAUSED ...\nSetting pipeline to NULL ...\n"))
	if detail != "Setting pipeline to NULL ..." {
		t.Errorf("scanCapsSize without an error: detail %q; want the last line", detail)
	}
}

func TestPixelsPerUnit(t *testing.T) {
	if got := PixelsPerUnit(&portalBackend{pxPerUnit: 1.7}); got != 1.7 {
		t.Errorf("PixelsPerUnit(portal) = %v, want 1.7", got)
	}
	if got := PixelsPerUnit(&x11Backend{}); got != 0 {
		t.Errorf("PixelsPerUnit(x11) = %v, want 0 (unknown)", got)
	}
}
