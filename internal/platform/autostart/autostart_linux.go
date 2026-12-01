package autostart

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Oppossome/recap-qt/internal/appinfo"
	"github.com/Oppossome/recap-qt/internal/platform/session"
)

// desktopPath is the XDG autostart entry: $XDG_CONFIG_HOME/autostart/recap-qt.desktop.
func desktopPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find config directory: %w", err)
	}
	return filepath.Join(dir, "autostart", "recap-qt.desktop"), nil
}

// desktopEntry is the autostart file content for exe.
func desktopEntry(exe string) string {
	// Exec field values with spaces or reserved characters must be quoted.
	quoted := exe
	if strings.ContainsAny(exe, " \t\"'\\$`") {
		r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "`", "\\`", `$`, `\$`)
		quoted = `"` + r.Replace(exe) + `"`
	}
	return strings.Join([]string{
		"[Desktop Entry]",
		"Type=Application",
		"Name=recap-qt",
		"Comment=Screenshot tool",
		"Exec=" + quoted + " daemon",
		"Icon=" + appinfo.ID,
		"Terminal=false",
		"X-GNOME-Autostart-enabled=true",
		"",
	}, "\n")
}

// Enabled reports whether recap-qt starts at login.
func Enabled() (bool, error) {
	if session.IsFlatpak() {
		return flatpakEnabled()
	}
	return xdgEnabled()
}

func enable(exe string) error {
	if session.IsFlatpak() {
		return flatpakSet(true)
	}
	return xdgEnable(exe)
}

func disable() error {
	if session.IsFlatpak() {
		return flatpakSet(false)
	}
	return xdgDisable()
}

// xdgEnabled reports whether the XDG autostart entry is present and active.
func xdgEnabled() (bool, error) {
	path, err := desktopPath()
	if err != nil {
		return false, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read %s: %w", path, err)
	}
	// Desktops disable entries with Hidden=true instead of deleting them.
	return !strings.Contains(string(data), "\nHidden=true"), nil
}

func xdgEnable(exe string) error {
	path, err := desktopPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create autostart directory: %w", err)
	}
	if err := os.WriteFile(path, []byte(desktopEntry(exe)), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func xdgDisable() error {
	path, err := desktopPath()
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}
