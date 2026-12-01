package autostart

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/Oppossome/recap-qt/internal/appinfo"
	"github.com/Oppossome/recap-qt/internal/platform/portal"
)

// Inside Flatpak, recap-qt cannot write the host's ~/.config/autostart; the
// Background portal does it on its behalf.

// portalTimeout bounds the RequestBackground call, which may wait for the
// user to answer a permission dialog.
const portalTimeout = 2 * time.Minute

// flatpakMarkerPath records the last state the portal accepted. The portal
// has no query method, and the host autostart file is outside the sandbox.
func flatpakMarkerPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find config directory: %w", err)
	}
	return filepath.Join(dir, "recap-qt", "autostart-enabled"), nil
}

func flatpakEnabled() (bool, error) {
	path, err := flatpakMarkerPath()
	if err != nil {
		return false, err
	}
	_, err = os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("check %s: %w", path, err)
	}
	return true, nil
}

func flatpakSet(on bool) error {
	ctx, cancel := context.WithTimeout(context.Background(), portalTimeout)
	defer cancel()
	if err := requestBackground(ctx, on); err != nil {
		return err
	}
	path, err := flatpakMarkerPath()
	if err != nil {
		return err
	}
	if !on {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove %s: %w", path, err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

// requestBackground asks org.freedesktop.portal.Background to turn starting
// at login on or off, and fails if the portal does not grant it.
func requestBackground(ctx context.Context, autostart bool) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("connect to session bus: %w", err)
	}
	defer func() { _ = conn.Close() }()
	res, err := portal.Call(ctx, conn, "org.freedesktop.portal.Background.RequestBackground", backgroundOptions(autostart), "")
	if err != nil {
		return fmt.Errorf("request background permission: %w", err)
	}
	return checkBackgroundResult(res, autostart)
}

func backgroundOptions(autostart bool) map[string]dbus.Variant {
	return map[string]dbus.Variant{
		"reason":      dbus.MakeVariant("Start recap-qt when you log in"),
		"autostart":   dbus.MakeVariant(autostart),
		"commandline": dbus.MakeVariant([]string{appinfo.Name, "daemon"}),
	}
}

// checkBackgroundResult verifies the portal applied the requested state.
func checkBackgroundResult(res map[string]dbus.Variant, want bool) error {
	v, ok := res["autostart"]
	if !ok {
		return errors.New("background portal response has no autostart result")
	}
	got, ok := v.Value().(bool)
	if !ok {
		return fmt.Errorf("background portal autostart result has type %T", v.Value())
	}
	if got != want {
		return fmt.Errorf("background portal set autostart to %v, want %v (denied in system settings?)", got, want)
	}
	return nil
}
