package app

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/godbus/dbus/v5"
)

// openFolder shows dir in the file manager, creating it if needed.
func openFolder(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create %s: %w", dir, err)
	}
	opener := "xdg-open"
	if runtime.GOOS == "windows" {
		opener = "explorer"
	}
	cmd := exec.Command(opener, dir)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("open %s with %s: %w", dir, opener, err)
	}
	go func() {
		// explorer exits with status 1 even on success, so only log.
		if err := cmd.Wait(); err != nil && runtime.GOOS != "windows" {
			slog.Warn("file manager exited with an error", "cmd", opener, "err", err)
		}
	}()
	return nil
}

// revealTimeout bounds the file manager's D-Bus call.
const revealTimeout = 3 * time.Second

// revealFile shows path selected in the file manager. On Linux it asks the
// file manager over the org.freedesktop.FileManager1 D-Bus interface and
// falls back to opening the folder when no file manager provides it.
func revealFile(path string) error {
	if runtime.GOOS == "windows" {
		// explorer exits with status 1 even on success, so only start it.
		if err := exec.Command("explorer", "/select,"+path).Start(); err != nil {
			return fmt.Errorf("open explorer: %w", err)
		}
		return nil
	}
	err := showItems(path)
	if err == nil {
		return nil
	}
	slog.Debug("file manager cannot select files; opening the folder", "err", err)
	return openFolder(filepath.Dir(path))
}

// showItems calls FileManager1.ShowItems for path.
func showItems(path string) error {
	conn, err := dbus.SessionBus()
	if err != nil {
		return fmt.Errorf("connect to session bus: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), revealTimeout)
	defer cancel()
	uri := (&url.URL{Scheme: "file", Path: path}).String()
	obj := conn.Object("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1")
	if err := obj.CallWithContext(ctx, "org.freedesktop.FileManager1.ShowItems", 0, []string{uri}, "").Err; err != nil {
		return fmt.Errorf("FileManager1.ShowItems: %w", err)
	}
	return nil
}
