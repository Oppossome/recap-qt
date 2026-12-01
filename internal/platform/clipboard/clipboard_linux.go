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

	"github.com/Oppossome/recap-qt/internal/platform/session"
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
	switch session.Detect(env) {
	case session.Wayland:
		return wlCopy, nil
	case session.X11:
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
	stderr, err := os.CreateTemp("", "recap-qt-clipboard-*.log")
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

// WriteText puts s on the clipboard as UTF-8 text.
func WriteText(ctx context.Context, s string) error {
	t, err := selectTool(os.Getenv)
	if err != nil {
		return err
	}
	return run(ctx, t, textMIME(t), strings.NewReader(s))
}

// textMIME is the target name each tool uses for UTF-8 text.
func textMIME(t tool) string {
	if t.name == xclip.name {
		return "UTF8_STRING"
	}
	return "text/plain;charset=utf-8"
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
