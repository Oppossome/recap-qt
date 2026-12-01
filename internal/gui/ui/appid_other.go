//go:build !windows

package ui

// setAppUserModelID is Windows-only; elsewhere the desktop file name
// identifies the application.
func setAppUserModelID(string) error { return nil }
