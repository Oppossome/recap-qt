package app

import (
	"context"
	"slices"
	"strings"

	"github.com/Oppossome/recap-qt/internal/platform/portal"
	"github.com/Oppossome/recap-qt/internal/platform/session"
)

type platformProbes struct {
	flatpak func() bool
	portal  func(ctx context.Context) (portal.Diagnosis, error)
}

func systemPlatformProbes() platformProbes {
	return platformProbes{flatpak: session.IsFlatpak, portal: portal.Diagnose}
}

func sessionChecks(p probes) []Check {
	display := Check{Name: "display server", Status: StatusFail, Detail: "no graphical session detected", Hint: "run recap-qt inside a Wayland or X11 session"}
	if kind := session.Detect(p.env); kind != session.Unknown {
		display = Check{Name: "display server", Status: StatusOK, Detail: kind.String()}
	}
	checks := []Check{display}
	desktop := p.env("XDG_CURRENT_DESKTOP")
	if desktop == "" {
		desktop = "unknown (XDG_CURRENT_DESKTOP is unset)"
	}
	checks = append(checks, Check{Name: "desktop", Status: StatusInfo, Detail: desktop})
	sandbox := "none"
	if p.platform.flatpak() {
		sandbox = "Flatpak (KWin backends unavailable; portal is used)"
	}
	return append(checks, Check{Name: "sandbox", Status: StatusInfo, Detail: sandbox})
}

func recordingChecks(ctx context.Context, p probes) []Check {
	kind := session.Detect(p.env)
	if kind == session.Unknown {
		return nil
	}
	checks := []Check{toolCheck(p, "ffmpeg", StatusWarn, "install ffmpeg to record the screen")}
	if kind == session.X11 {
		return checks
	}
	checks = append(checks, toolCheck(p, "gst-launch-1.0", StatusWarn, "install GStreamer (gst-launch-1.0) to record on Wayland"))
	inspect := toolCheck(p, "gst-inspect-1.0", StatusWarn, "install the GStreamer tools to check its plugins")
	if inspect.Status != StatusOK {
		return append(checks, inspect)
	}
	for _, el := range []struct{ name, pkg string }{
		{"pipewiresrc", "the GStreamer PipeWire plugin"},
		{"x264enc", "gst-plugins-ugly"},
	} {
		c := Check{Name: "gstreamer " + el.name, Status: StatusOK, Detail: "available"}
		if out, err := p.run(ctx, "gst-inspect-1.0", el.name); err != nil {
			c.Status, c.Detail, c.Hint = StatusWarn, "missing: "+outputSummary(out, err), "install "+el.pkg
		}
		checks = append(checks, c)
	}
	return checks
}

// outputSummary is the first line of a failed command's output, or err.
func outputSummary(out []byte, err error) string {
	if line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n"); line != "" {
		return line
	}
	return err.Error()
}

func clipboardChecks(p probes) []Check {
	switch session.Detect(p.env) {
	case session.Wayland:
		return []Check{toolCheck(p, "wl-copy", StatusFail, "install wl-clipboard")}
	case session.X11:
		return []Check{toolCheck(p, "xclip", StatusFail, "install xclip")}
	default:
		return nil
	}
}

func hotkeyChecks(p probes) []Check {
	switch session.Detect(p.env) {
	case session.Wayland:
		return []Check{{Name: "hotkeys", Status: StatusInfo, Detail: "GlobalShortcuts portal (see Desktop portal)"}}
	case session.X11:
		return []Check{{Name: "hotkeys", Status: StatusOK, Detail: "X11 key grabs"}}
	default:
		return nil
	}
}

// requiredPortals are the interfaces recap-qt uses on Wayland and the
// feature each one provides.
var requiredPortals = []struct{ iface, feature string }{
	{"org.freedesktop.portal.Screenshot", "screenshots"},
	{"org.freedesktop.portal.ScreenCast", "recording"},
	{"org.freedesktop.portal.GlobalShortcuts", "hotkeys"},
}

func portalChecks(ctx context.Context, p probes) []Check {
	if session.Detect(p.env) != session.Wayland {
		return nil
	}
	d, err := p.platform.portal(ctx)
	if err != nil {
		return []Check{{Name: "xdg-desktop-portal", Status: StatusFail, Detail: err.Error(), Hint: "install and start xdg-desktop-portal and your desktop's backend"}}
	}
	frontend := Check{Name: "frontend", Status: StatusOK, Detail: "running"}
	if d.Stale {
		frontend = Check{
			Name: "frontend", Status: StatusFail,
			Detail: "started without XDG_CURRENT_DESKTOP, so it hides desktop-specific portals",
			Hint:   portal.RestartHint,
		}
	}
	checks := []Check{frontend}
	for _, rp := range requiredPortals {
		short := strings.TrimPrefix(rp.iface, "org.freedesktop.portal.")
		c := Check{Name: short, Status: StatusOK, Detail: "available"}
		if !slices.Contains(d.Interfaces, rp.iface) {
			c.Status, c.Detail = StatusWarn, "missing: no "+rp.feature+" through the portal"
			if d.Stale {
				c.Hint = portal.RestartHint
			}
		}
		checks = append(checks, c)
	}
	return checks
}
