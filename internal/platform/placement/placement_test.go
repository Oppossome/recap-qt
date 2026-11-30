package placement

import (
	"image"
	"testing"
)

func TestBottomLeft(t *testing.T) {
	work := image.Rect(0, 0, 1920, 1040) // taskbar below 1040
	size := image.Pt(300, 200)
	cases := []struct {
		name  string
		work  image.Rectangle
		below int
		want  image.Point
	}{
		{"lowest popup", work, 0, image.Pt(16, 1040-16-200)},
		{"stacked above another", work, 212, image.Pt(16, 1040-16-200-212)},
		{"second monitor with offset", image.Rect(1920, 100, 3840, 1180), 0, image.Pt(1936, 1180-16-200)},
		{"too high a stack clamps to top", work, 2000, image.Pt(16, 0)},
		{"work area smaller than popup", image.Rect(0, 0, 200, 100), 0, image.Pt(0, 0)},
	}
	for _, c := range cases {
		if got := bottomLeft(c.work, size, PopupMargin, c.below); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestContainingRect(t *testing.T) {
	a, b := image.Rect(0, 0, 100, 100), image.Rect(100, 0, 200, 100)
	if r, ok := containingRect([]image.Rectangle{a, b}, image.Pt(150, 50)); !ok || r != b {
		t.Errorf("got %v %v", r, ok)
	}
	if r, ok := containingRect([]image.Rectangle{a, b}, image.Pt(500, 500)); !ok || r != a {
		t.Errorf("fallback: got %v %v", r, ok)
	}
	if _, ok := containingRect(nil, image.Pt(0, 0)); ok {
		t.Error("empty: expected !ok")
	}
}

func TestTopCenter(t *testing.T) {
	pos := TopCenter(12)
	if got := pos(image.Rect(1920, 0, 3840, 1080), image.Pt(400, 50)); got != image.Pt(1920+760, 12) {
		t.Errorf("got %v", got)
	}
	if got := pos(image.Rect(0, 30, 300, 1000), image.Pt(400, 50)); got != image.Pt(0, 42) {
		t.Errorf("wider than work area: got %v", got)
	}
	if got := PopupPosition(212, 2)(image.Rect(0, 0, 3840, 2080), image.Pt(600, 400)); got != image.Pt(32, 2080-32-400-424) {
		t.Errorf("stacked popup at scale 2: got %v", got)
	}
}

func TestPinTitle(t *testing.T) {
	cases := []struct {
		pin   Pin
		title string
	}{
		{Pin{Slot: 2, HasOrigin: true, Origin: image.Pt(-1920, 340), Opacity: 70}, "goshot pin 2 at -1920,340 opacity 70"},
		{Pin{Slot: 0, Opacity: 100}, "goshot pin 0 opacity 100"},
	}
	for _, c := range cases {
		if got := PinTitle(c.pin); got != c.title {
			t.Errorf("title = %q, want %q", got, c.title)
		}
		if got, ok := ParsePinTitle(c.title); !ok || got != c.pin {
			t.Errorf("parse %q = %+v, %v", c.title, got, ok)
		}
	}
	for _, bad := range []string{
		"goshot quick access 0",
		"goshot pin 2",
		"goshot pin x at 1,2 opacity 3",
		"goshot pin 2 at 1,2 opacity 70 extra",
	} {
		if _, ok := ParsePinTitle(bad); ok {
			t.Errorf("%q: expected no match", bad)
		}
	}
}

func TestCenter(t *testing.T) {
	if got := Center()(image.Rect(100, 0, 1100, 800), image.Pt(200, 100)); got != image.Pt(500, 350) {
		t.Errorf("got %v", got)
	}
}

func TestRecordingPartTitle(t *testing.T) {
	cases := []struct {
		part   RecordingPart
		origin image.Point
		title  string
	}{
		{RecordingBar, image.Pt(640, 900), "goshot recording bar at 640,900"},
		{RecordingFrame(3), image.Pt(-1922, -2), "goshot recording frame 3 at -1922,-2"},
	}
	for _, c := range cases {
		if got := RecordingPartTitle(c.part, c.origin); got != c.title {
			t.Errorf("RecordingPartTitle(%q, %v) = %q, want %q", c.part, c.origin, got, c.title)
		}
		part, origin, ok := ParseRecordingPartTitle(c.title)
		if !ok || part != c.part || origin != c.origin {
			t.Errorf("ParseRecordingPartTitle(%q) = %q, %v, %v", c.title, part, origin, ok)
		}
	}
	for _, bad := range []string{RecordingTitle, "goshot recording frame 4 at 1,2", "goshot recording bar", "goshot pin 0 opacity 100"} {
		if _, _, ok := ParseRecordingPartTitle(bad); ok {
			t.Errorf("ParseRecordingPartTitle(%q) matched", bad)
		}
	}
}

func TestHandleConstructors(t *testing.T) {
	if h := X11Handle(42); h.Kind != HandleX11 || h.XID != 42 {
		t.Errorf("X11Handle = %+v", h)
	}
	if h := Win32Handle(7); h.Kind != HandleWin32 || h.HWND != 7 {
		t.Errorf("Win32Handle = %+v", h)
	}
	if h := WaylandHandle(); h.Kind != HandleWayland {
		t.Errorf("WaylandHandle = %+v", h)
	}
	if got := (Handle{}).Kind.String(); got != "unknown" {
		t.Errorf("zero handle kind = %q, want unknown", got)
	}
}

func TestPlaceRejectsUnknownHandle(t *testing.T) {
	if err := Place(Handle{}, Center()); err == nil {
		t.Error("Place(unknown handle) succeeded, want an error")
	}
}
