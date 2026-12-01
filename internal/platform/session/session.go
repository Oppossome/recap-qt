// Package session identifies the graphical desktop session recap-qt runs in.
package session

import (
	"os"
	"strings"
)

// Kind is the display server protocol of a session.
type Kind int

// Session kinds.
const (
	Unknown Kind = iota // no graphical session detected
	Wayland
	X11
)

// String names the kind for display.
func (k Kind) String() string {
	switch k {
	case Wayland:
		return "Wayland"
	case X11:
		return "X11"
	default:
		return "unknown"
	}
}

// Detect reports the session kind from the environment (pass os.Getenv).
// XDG_SESSION_TYPE wins; without it, WAYLAND_DISPLAY and then DISPLAY decide.
func Detect(env func(string) string) Kind {
	session := strings.ToLower(env("XDG_SESSION_TYPE"))
	switch {
	case session == "wayland" || (session == "" && env("WAYLAND_DISPLAY") != ""):
		return Wayland
	case session == "x11" || env("DISPLAY") != "":
		return X11
	default:
		return Unknown
	}
}

// IsKDE reports whether the desktop is KDE Plasma.
func IsKDE(env func(string) string) bool {
	return strings.Contains(strings.ToUpper(env("XDG_CURRENT_DESKTOP")), "KDE")
}

// flatpakInfo exists at the root of every Flatpak sandbox.
var flatpakInfo = "/.flatpak-info"

// IsFlatpak reports whether recap-qt runs inside a Flatpak sandbox.
func IsFlatpak() bool {
	_, err := os.Stat(flatpakInfo)
	return err == nil
}
