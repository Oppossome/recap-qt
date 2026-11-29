package placement

import (
	"fmt"
	"os"

	"github.com/Oppossome/goshot/internal/platform/session"
)

// placementMode describes how popups get positioned in this session.
type placementMode int

const (
	placementNative     placementMode = iota // goshot moves windows itself (X11)
	placementKWinScript                      // KDE Wayland: KWin script
	placementCompositor                      // other Wayland: compositor decides
)

func detectPlacement(env func(string) string) placementMode {
	switch {
	case session.Detect(env) != session.Wayland:
		return placementNative
	case session.IsKDE(env):
		return placementKWinScript
	default:
		return placementCompositor
	}
}

// StartPlacement prepares popup positioning for the session and returns a
// function that undoes it. It returns ErrCompositorPlaced (with a no-op stop
// function) when popups cannot be positioned in this session.
func StartPlacement() (stop func() error, err error) {
	noop := func() error { return nil }
	switch detectPlacement(os.Getenv) {
	case placementKWinScript:
		s, err := loadKWinScript()
		if err != nil {
			return noop, fmt.Errorf("load kwin placement script: %w", err)
		}
		return s.Unload, nil
	case placementCompositor:
		return noop, ErrCompositorPlaced
	default:
		return noop, nil
	}
}
