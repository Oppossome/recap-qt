package capture

import (
	"fmt"
	"os"
	"strings"
)

var getenv = os.Getenv

// autoBackends returns the preferred backend chain for the current session.
func autoBackends(env func(string) string) []Backend {
	session := strings.ToLower(env("XDG_SESSION_TYPE"))
	isKDE := strings.Contains(strings.ToUpper(env("XDG_CURRENT_DESKTOP")), "KDE")
	switch {
	case session == "wayland" || (session == "" && env("WAYLAND_DISPLAY") != ""):
		if isKDE {
			return []Backend{BackendKWin, BackendPortal}
		}
		return []Backend{BackendPortal}
	case session == "x11" || env("DISPLAY") != "":
		return []Backend{BackendX11}
	default:
		return nil
	}
}

func open(b Backend) (Capturer, error) {
	switch b {
	case BackendKWin:
		return newKWinCapturer()
	case BackendPortal:
		return newPortalCapturer()
	case BackendX11:
		return newX11Capturer()
	default:
		return nil, fmt.Errorf("capture backend %q is not available on Linux", b)
	}
}
