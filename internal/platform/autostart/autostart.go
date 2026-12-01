// Package autostart starts recap-qt's daemon when the user logs in.
package autostart

import (
	"fmt"
	"os"
	"path/filepath"
)

// executable returns the absolute path of the running recap-qt binary.
func executable() (string, error) {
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
	exe, err := executable()
	if err != nil {
		return err
	}
	return enable(exe)
}
