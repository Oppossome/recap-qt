package capture

import (
	"errors"
	"fmt"
	"os"

	"github.com/Oppossome/recap-qt/internal/platform/session"
)

var (
	getenv    = os.Getenv
	inFlatpak = session.IsFlatpak
)

// errKWinInFlatpak explains why an explicit kwin backend fails in a sandbox.
var errKWinInFlatpak = errors.New("capture backend kwin is unavailable inside Flatpak: KWin cannot authorise sandboxed apps (use portal)")

// autoBackends returns the preferred backend chain for the current session.
func autoBackends(env func(string) string) []Backend {
	switch session.Detect(env) {
	case session.Wayland:
		if session.IsKDE(env) && !inFlatpak() {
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
		if inFlatpak() {
			return nil, errKWinInFlatpak
		}
		return newKWinCapturer()
	case BackendPortal:
		return newPortalCapturer()
	case BackendX11:
		return newX11Capturer()
	default:
		return nil, fmt.Errorf("capture backend %q is not available on Linux", b)
	}
}
