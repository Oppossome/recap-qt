package clipboard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"strings"
)

// tool is an external clipboard program that reads data on stdin.
type tool struct {
	name string
	args func(mime string) []string
}

var (
	wlCopy = tool{"wl-copy", func(mime string) []string { return []string{"--type", mime} }}
	xclip  = tool{"xclip", func(mime string) []string { return []string{"-selection", "clipboard", "-t", mime, "-i"} }}
)

// selectTool picks the clipboard program for the current session.
func selectTool(env func(string) string) (tool, error) {
	session := strings.ToLower(env("XDG_SESSION_TYPE"))
	switch {
	case session == "wayland" || (session == "" && env("WAYLAND_DISPLAY") != ""):
		return wlCopy, nil
	case session == "x11" || env("DISPLAY") != "":
		return xclip, nil
	default:
		return tool{}, errors.New("clipboard: no graphical session detected")
	}
}

// WriteImage puts img on the clipboard as image/png.
func WriteImage(ctx context.Context, img image.Image) error {
	data, err := encodePNG(img)
	if err != nil {
		return err
	}
	t, err := selectTool(os.Getenv)
	if err != nil {
		return err
	}
	return run(ctx, t, "image/png", bytes.NewReader(data))
}

// run executes the tool. Both wl-copy and xclip fork a background process that
// keeps serving the selection, so stderr goes to a temp file rather than a
// pipe (which the child would hold open, blocking Wait).
func run(ctx context.Context, t tool, mime string, stdin io.Reader) error {
	path, err := exec.LookPath(t.name)
	if err != nil {
		return fmt.Errorf("clipboard: %s not found in PATH (install it to enable copying): %w", t.name, err)
	}
	stderr, err := os.CreateTemp("", "goshot-clipboard-*.log")
	if err != nil {
		return fmt.Errorf("clipboard: create stderr file: %w", err)
	}
	defer func() {
		_ = stderr.Close()
		_ = os.Remove(stderr.Name())
	}()

	cmd := exec.CommandContext(ctx, path, t.args(mime)...)
	cmd.Stdin = stdin
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		msg, _ := os.ReadFile(stderr.Name())
		return fmt.Errorf("clipboard: %s failed: %w: %s", t.name, err, strings.TrimSpace(string(msg)))
	}
	return nil
}

// WriteFile puts a file on the clipboard as text/uri-list, which file
// managers and chat apps paste as the file itself.
func WriteFile(ctx context.Context, path string) error {
	t, err := selectTool(os.Getenv)
	if err != nil {
		return err
	}
	return run(ctx, t, "text/uri-list", strings.NewReader(uriList([]string{path})))
}
