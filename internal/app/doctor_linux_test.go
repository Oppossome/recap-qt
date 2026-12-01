package app

import (
	"context"
	"errors"
	"testing"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/platform/portal"
)

var testPortal = portal.Diagnosis{Interfaces: []string{
	"org.freedesktop.portal.GlobalShortcuts",
	"org.freedesktop.portal.ScreenCast",
	"org.freedesktop.portal.Screenshot",
}}

func testPlatformProbes() platformProbes {
	return platformProbes{
		flatpak: func() bool { return false },
		portal:  func(context.Context) (portal.Diagnosis, error) { return testPortal, nil },
	}
}

var kdeWayland = map[string]string{"XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "KDE"}

func TestHealthyWaylandReport(t *testing.T) {
	tools := []string{"ffmpeg", "gst-launch-1.0", "gst-inspect-1.0", "wl-copy", "tesseract"}
	r := buildReport(context.Background(), config.Default(), fakeProbes(kdeWayland, tools, ""))
	if r.Failed() {
		t.Fatalf("healthy session failed: %+v", r)
	}
	for _, s := range r {
		for _, c := range s.Checks {
			if c.Status == StatusWarn {
				t.Errorf("%s/%s: unexpected warning %q", s.Title, c.Name, c.Detail)
			}
		}
	}
}

func TestStalePortalSuggestsRestart(t *testing.T) {
	p := fakeProbes(kdeWayland, nil, "")
	p.platform.portal = func(context.Context) (portal.Diagnosis, error) {
		return portal.Diagnosis{Interfaces: []string{"org.freedesktop.portal.Screenshot"}, Stale: true}, nil
	}
	checks := portalChecks(context.Background(), p)
	if checks[0].Status != StatusFail || checks[0].Hint != portal.RestartHint {
		t.Fatalf("frontend check = %+v", checks[0])
	}
	for _, c := range checks[1:] {
		if c.Name != "Screenshot" && (c.Status != StatusWarn || c.Hint != portal.RestartHint) {
			t.Errorf("%s = %+v", c.Name, c)
		}
	}
}

func TestPortalUnreachable(t *testing.T) {
	p := fakeProbes(kdeWayland, nil, "")
	p.platform.portal = func(context.Context) (portal.Diagnosis, error) { return portal.Diagnosis{}, errors.New("no bus") }
	if checks := portalChecks(context.Background(), p); len(checks) != 1 || checks[0].Status != StatusFail {
		t.Fatalf("checks = %+v", checks)
	}
}

func TestMissingGStreamerPlugin(t *testing.T) {
	p := fakeProbes(kdeWayland, []string{"ffmpeg", "gst-launch-1.0", "gst-inspect-1.0"}, "")
	p.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if args[0] == "x264enc" {
			return []byte("No such element or plugin 'x264enc'\n"), errors.New("exit status 254")
		}
		return nil, nil
	}
	checks := recordingChecks(context.Background(), p)
	last := checks[len(checks)-1]
	if last.Name != "gstreamer x264enc" || last.Status != StatusWarn || last.Detail != "missing: No such element or plugin 'x264enc'" {
		t.Fatalf("x264enc check = %+v", last)
	}
}

func TestX11SkipsPortal(t *testing.T) {
	p := fakeProbes(map[string]string{"XDG_SESSION_TYPE": "x11"}, nil, "")
	if checks := portalChecks(context.Background(), p); checks != nil {
		t.Fatalf("checks = %+v", checks)
	}
}
