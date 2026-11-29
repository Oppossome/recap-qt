package app

import (
	"context"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/Oppossome/goshot/internal/beautify"
	"github.com/Oppossome/goshot/internal/config"
	gbeautify "github.com/Oppossome/goshot/internal/gui/beautify"
	"github.com/Oppossome/goshot/internal/output"
	"github.com/Oppossome/goshot/internal/platform/clipboard"
)

// autoBeautify applies the stored [beautify] style to an area capture
// (after_capture.beautify).
func autoBeautify(img *image.RGBA, cfg config.Config) (*image.RGBA, error) {
	style, err := cfg.Beautify.Style()
	if err != nil {
		return nil, err
	}
	// The stored radius is a preference; a small capture limits it.
	style.CornerRadius = min(style.CornerRadius, min(img.Rect.Dx(), img.Rect.Dy())/2)
	return beautify.Apply(img, style)
}

// beautifyCapture opens the beautify window for img, starting from the
// stored style. On Done it stores the chosen style (when the config path
// is known) and returns the new image; ok is false if the user cancelled.
func beautifyCapture(ctx context.Context, opts CaptureAreaOptions, img *image.RGBA) (*image.RGBA, bool, error) {
	cfg := opts.Config
	style, err := cfg.Beautify.Style()
	if err != nil {
		return nil, false, err
	}
	style, out, ok, err := gbeautify.Show(ctx, img, style, gbeautify.Actions{Copy: clipboard.WriteImage, Save: saver(cfg)})
	if err != nil || !ok {
		return nil, false, err
	}
	if opts.ConfigPath != "" {
		if err := storeBeautifyStyle(opts.ConfigPath, style); err != nil {
			slog.Warn("could not store the beautify style", "err", err)
			notifyError(ctx, "Could not remember the beautify style", err)
		}
	}
	return out, true, nil
}

// storeBeautifyStyle saves style as the config's [beautify] table, keeping
// everything else in the file as it is now.
func storeBeautifyStyle(path string, style beautify.Style) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	cfg.Beautify = config.BeautifyFromStyle(style)
	return config.Save(path, cfg)
}

// replaceImage atomically replaces the image file at path with img, in
// the format its extension names: the image is written next to it and
// renamed over it, so a failure leaves the old file intact.
func replaceImage(path string, img image.Image) error {
	tmp := filepath.Join(filepath.Dir(path), "."+filepath.Base(path)+".tmp"+filepath.Ext(path))
	_ = os.Remove(tmp)
	if err := output.Save(tmp, img); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}
