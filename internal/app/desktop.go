package app

import (
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"runtime"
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
