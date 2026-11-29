package ui

import (
	"image"
	"testing"
)

func TestMonitorAt(t *testing.T) {
	ms := []Monitor{
		{Bounds: image.Rect(0, 0, 1920, 1080)},
		{Bounds: image.Rect(1920, 0, 3840, 1080)},
	}
	if m, ok := monitorAt(ms, image.Pt(2000, 10)); !ok || m.Bounds != ms[1].Bounds {
		t.Errorf("point on the second output picked %v", m.Bounds)
	}
	if m, ok := monitorAt(ms, image.Pt(-5, -5)); !ok || m.Bounds != ms[0].Bounds {
		t.Errorf("point off every output picked %v, want the first", m.Bounds)
	}
	if _, ok := monitorAt(nil, image.Pt(0, 0)); ok {
		t.Error("no outputs reported ok")
	}
}
