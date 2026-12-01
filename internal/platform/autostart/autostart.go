// Package autostart starts recap-qt's daemon when the user logs in.
package autostart

import (
	"fmt"
	"os"
	"path/filepath"
)

// launcher returns the command that starts recap-qt at login. Packagers
// whose executable path is unstable or skips environment setup point it at
// a stable launcher:
//   - $APPIMAGE: the AppImage file itself (the running binary lives in a
//     temporary mount);
//   - $RECAP_QT_EXEC: set by packaging wrappers (Nix sets "recap-qt", which
//     survives upgrades and keeps the wrapper's environment).
//
// Otherwise it is the absolute path of the running binary.
func launcher(env func(string) string) (string, error) {
	if p := env("APPIMAGE"); p != "" {
		return p, nil
	}
	if p := env("RECAP_QT_EXEC"); p != "" {
		return p, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("find recap-qt executable: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return exe, nil
}

// Set enables or disables starting at login.
func Set(on bool) error {
	if !on {
		return disable()
	}
	exe, err := launcher(os.Getenv)
	if err != nil {
		return err
	}
	return enable(exe)
}
