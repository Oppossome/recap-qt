// Package app implements goshot's user-facing actions.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/Oppossome/goshot/internal/capture"
	"github.com/Oppossome/goshot/internal/clipboard"
	"github.com/Oppossome/goshot/internal/output"
)

// CaptureScreenOptions configures a non-interactive full-desktop capture.
type CaptureScreenOptions struct {
	Backend capture.Backend
	// OutputPath is the file to write. Empty means the default screenshot
	// folder with a timestamped name.
	OutputPath string
	// NoSave skips writing a file (only valid together with Clipboard).
	NoSave    bool
	Clipboard bool
}

// Validate checks option combinations.
func (o CaptureScreenOptions) Validate() error {
	if o.NoSave && !o.Clipboard {
		return errors.New("--no-save requires --clipboard, otherwise the capture would be discarded")
	}
	if o.NoSave && o.OutputPath != "" {
		return errors.New("--no-save and --output are mutually exclusive")
	}
	return nil
}

// CaptureScreenResult reports what the capture produced.
type CaptureScreenResult struct {
	Path    string // empty when NoSave
	Backend string
}

// CaptureScreen grabs every screen, composes them and saves and/or copies the
// result.
func CaptureScreen(ctx context.Context, opts CaptureScreenOptions) (CaptureScreenResult, error) {
	if err := opts.Validate(); err != nil {
		return CaptureScreenResult{}, err
	}
	capturer, err := capture.New(opts.Backend)
	if err != nil {
		return CaptureScreenResult{}, fmt.Errorf("open capture backend: %w", err)
	}
	defer func() { _ = capturer.Close() }()

	shots, err := capturer.CaptureScreens(ctx)
	if err != nil {
		return CaptureScreenResult{}, fmt.Errorf("capture screens: %w", err)
	}
	img, union, err := capture.Compose(shots)
	if err != nil {
		return CaptureScreenResult{}, err
	}
	slog.Debug("captured", "backend", capturer.Name(), "screens", len(shots), "bounds", union)

	result := CaptureScreenResult{Backend: capturer.Name()}
	if !opts.NoSave {
		path, err := resolveOutputPath(opts.OutputPath, time.Now())
		if err != nil {
			return CaptureScreenResult{}, err
		}
		if err := output.Save(path, img); err != nil {
			return CaptureScreenResult{}, err
		}
		result.Path = path
	}
	if opts.Clipboard {
		if err := clipboard.WriteImage(ctx, img); err != nil {
			return result, fmt.Errorf("copy to clipboard: %w", err)
		}
	}
	return result, nil
}

func resolveOutputPath(requested string, now time.Time) (string, error) {
	if requested != "" {
		return filepath.Abs(requested)
	}
	dir, err := output.DefaultDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, output.Filename(now, output.FormatPNG)), nil
}
