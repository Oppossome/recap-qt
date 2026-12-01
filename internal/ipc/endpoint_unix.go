//go:build !windows

package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
)

// socketPath is the per-user socket: $XDG_RUNTIME_DIR/recap-qt.sock, falling
// back to the temp dir with the uid in the name. Inside Flatpak each `flatpak
// run` gets a private $XDG_RUNTIME_DIR, so the socket goes in the app's
// shared $XDG_RUNTIME_DIR/app/$FLATPAK_ID directory instead.
var socketPath = func() string { return socketPathFor(os.Getenv) }

func socketPathFor(env func(string) string) string {
	if dir := env("XDG_RUNTIME_DIR"); dir != "" {
		if id := env("FLATPAK_ID"); id != "" {
			return filepath.Join(dir, "app", id, "recap-qt.sock")
		}
		return filepath.Join(dir, "recap-qt.sock")
	}
	return filepath.Join(os.TempDir(), fmt.Sprintf("recap-qt-%d.sock", os.Getuid()))
}

// Listen claims the daemon endpoint. It returns ErrAlreadyRunning if a live
// daemon owns it, and replaces a stale socket left by a crashed daemon.
func Listen(ctx context.Context) (net.Listener, error) {
	path := socketPath()
	ln, err := listenUnix(path)
	if err == nil {
		return ln, nil
	}
	if !errors.Is(err, syscall.EADDRINUSE) {
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	// Something is there: a live daemon, or a stale socket file.
	if conn, derr := (&net.Dialer{}).DialContext(ctx, "unix", path); derr == nil {
		_ = conn.Close()
		return nil, ErrAlreadyRunning
	}
	if err := os.Remove(path); err != nil {
		return nil, fmt.Errorf("remove stale socket %s: %w", path, err)
	}
	ln, err = listenUnix(path)
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", path, err)
	}
	return ln, nil
}

func listenUnix(path string) (net.Listener, error) {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err //nolint:wrapcheck // wrapped by Listen
	}
	// Only the owner may connect.
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return nil, fmt.Errorf("restrict socket permissions: %w", err)
	}
	return ln, nil
}

func dial(ctx context.Context) (net.Conn, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "unix", socketPath())
	if err == nil {
		return conn, nil
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT) {
		return nil, ErrNoDaemon
	}
	return nil, fmt.Errorf("connect to daemon: %w", err)
}
