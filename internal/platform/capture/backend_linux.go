package capture

import (
	"fmt"
	"os"

	"github.com/Oppossome/recap-qt/internal/platform/session"
)

var getenv = os.Getenv

// autoBackends returns the preferred backend chain for the current session.
func autoBackends(env func(string) string) []Backend {
	switch session.Detect(env) {
	case session.Wayland:
		if session.IsKDE(env) {
			return []Backend{BackendKWin, BackendPortal}
		}
		return []Backend{BackendPortal}
	case session.X11:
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
