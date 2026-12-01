package placement

import (
	"fmt"
	"os"
	"sync"

	"github.com/Oppossome/recap-qt/internal/platform/session"
)

// placementMode describes how popups get positioned in this session.
type placementMode int

const (
	placementNative     placementMode = iota // recap-qt moves windows itself (X11)
	placementKWinScript                      // KDE Wayland: KWin script
	placementCompositor                      // other Wayland: compositor decides
)

// inFlatpak is replaceable in tests.
var inFlatpak = session.IsFlatpak

func detectPlacement(env func(string) string) placementMode {
	switch {
	case session.Detect(env) != session.Wayland:
		return placementNative
	// A sandboxed app cannot load KWin scripts (no org.kde.KWin access), so
	// in Flatpak the compositor places windows.
	case session.IsKDE(env) && !inFlatpak():
		return placementKWinScript
	default:
		return placementCompositor
	}
}

// The KWin script is shared: popups and recording windows each hold a reference, and it
// is unloaded when the last one is released.
var (
	scriptMu   sync.Mutex
	scriptRefs int
	script     *kwinScript
)

// StartPlacement prepares popup and recording window positioning for the session and
// returns a function that undoes it. Calls may overlap; each must call its
// stop function once. It returns ErrCompositorPlaced (with a no-op stop
// function) when windows cannot be positioned in this session.
func StartPlacement() (stop func() error, err error) {
	noop := func() error { return nil }
	switch detectPlacement(os.Getenv) {
	case placementKWinScript:
		return acquireScript()
	case placementCompositor:
		return noop, ErrCompositorPlaced
	default:
		return noop, nil
	}
}

func acquireScript() (func() error, error) {
	scriptMu.Lock()
	defer scriptMu.Unlock()
	if scriptRefs == 0 {
		s, err := loadKWinScript()
		if err != nil {
			return func() error { return nil }, fmt.Errorf("load kwin placement script: %w", err)
		}
		script = s
	}
	scriptRefs++
	var once sync.Once
	return func() error {
		var err error
		once.Do(func() { err = releaseScript() })
		return err
	}, nil
}

func releaseScript() error {
	scriptMu.Lock()
	defer scriptMu.Unlock()
	scriptRefs--
	if scriptRefs > 0 {
		return nil
	}
	s := script
	script = nil
	return s.Unload()
}
