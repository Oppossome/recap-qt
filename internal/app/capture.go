// Package app implements recap-qt's user-facing actions.
package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"time"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/output"
	"github.com/Oppossome/recap-qt/internal/platform/clipboard"
)

// CaptureScreenOptions configures a non-interactive full-desktop capture.
type CaptureScreenOptions struct {
	Config config.Config
	// OutputPath is the file to write. Empty means the configured folder
	// with a timestamped name.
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
	frozen, err := grab(ctx, opts.Config.Backend, false)
	if err != nil {
		return CaptureScreenResult{}, err
	}
	img := frozen.image

	result := CaptureScreenResult{Backend: frozen.backend}
	if !opts.NoSave {
		path := opts.OutputPath
		if path != "" {
			if path, err = filepath.Abs(path); err != nil {
				return result, fmt.Errorf("resolve output path: %w", err)
			}
			err = output.Save(path, img)
		} else {
			path, err = saver(opts.Config)(img)
		}
		if err != nil {
			return result, err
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

// capturePath is where a capture taken at now is saved under cfg.
func capturePath(cfg config.Config, now time.Time) (string, error) {
	dir, err := cfg.ResolvedSaveDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, output.Filename(now, cfg.Format)), nil
}

// saver returns a function that saves images to the configured folder in
// the configured format, as used by the Quick Access popup's Save.
func saver(cfg config.Config) func(image.Image) (string, error) {
	return func(img image.Image) (string, error) {
		path, err := capturePath(cfg, time.Now())
		if err != nil {
			return "", err
		}
		if err := output.Save(path, img); err != nil {
			return "", err
		}
		return path, nil
	}
}
