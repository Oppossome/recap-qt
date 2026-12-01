package app

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/Oppossome/recap-qt/internal/annotate"
	"github.com/Oppossome/recap-qt/internal/beautify"
	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/gui/editor"
	"github.com/Oppossome/recap-qt/internal/output"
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

// editCapture opens the editor for img (or src, whose annotations stay
// editable), starting from the stored Beautify style and switch. On Done it stores them (when the config path is known)
// and returns the new image; ok is false if the user cancelled.
// editSource is a capture before its annotations were rendered.
type editSource struct {
	base   *image.RGBA
	shapes annotate.State
}

func editCapture(ctx context.Context, opts CaptureAreaOptions, img *image.RGBA, src *editSource) (*image.RGBA, bool, error) {
	style, err := opts.Config.Beautify.Style()
	if err != nil {
		return nil, false, err
	}
	in := editor.Input{Image: img, Style: style, Beautify: opts.Config.Beautify.Enabled}
	if src != nil {
		in.Image, in.Shapes = src.base, src.shapes
	}
	out, ok, err := editor.ShowWindow(ctx, in)
	if err != nil || !ok {
		return nil, false, err
	}
	if opts.ConfigPath != "" {
		if err := storeBeautify(opts.ConfigPath, out.Style, out.Beautify); err != nil {
			slog.Warn("could not store the beautify style", "err", err)
			notifyError(ctx, "Could not remember the beautify style", err)
		}
	}
	return out.Image, true, nil
}

// storeBeautify saves style and whether Beautify is on as the config's
// [beautify] table, keeping everything else in the file as it is now.
func storeBeautify(path string, style beautify.Style, enabled bool) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	cfg.Beautify = config.BeautifyFromStyle(style)
	cfg.Beautify.Enabled = enabled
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

// beautifySample is a stand-in screenshot for editing the default style: a
// dark app window with a sidebar and lines of text.
func beautifySample() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 960, 600))
	fill := func(r image.Rectangle, c color.NRGBA) {
		draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(img.Rect, color.NRGBA{R: 0x1e, G: 0x1f, B: 0x24, A: 0xff})
	fill(image.Rect(0, 0, 960, 40), color.NRGBA{R: 0x2a, G: 0x2c, B: 0x33, A: 0xff})
	fill(image.Rect(0, 40, 250, 600), color.NRGBA{R: 0x24, G: 0x26, B: 0x2c, A: 0xff})
	for i, c := range []color.NRGBA{{R: 0xff, G: 0x5f, B: 0x57, A: 0xff}, {R: 0xfe, G: 0xbc, B: 0x2e, A: 0xff}, {R: 0x28, G: 0xc8, B: 0x40, A: 0xff}} {
		x := 20 + i*22
		fill(image.Rect(x, 14, x+12, 26), c)
	}
	for i := range 5 {
		c := color.NRGBA{R: 0x3a, G: 0x3d, B: 0x46, A: 0xff}
		if i == 1 {
			c = color.NRGBA{R: 0x3d, G: 0x8b, B: 0xff, A: 0xff}
		}
		y := 80 + i*48
		fill(image.Rect(24, y, 200, y+16), c)
	}
	lines := []color.NRGBA{{R: 0x98, G: 0xc3, B: 0x79, A: 0xff}, {R: 0xc6, G: 0x78, B: 0xdd, A: 0xff}, {R: 0x61, G: 0xaf, B: 0xef, A: 0xff}, {R: 0x5c, G: 0x63, B: 0x70, A: 0xff}}
	for i := range 12 {
		y := 80 + i*38
		w := 200 + (i*137)%420
		fill(image.Rect(290, y, 290+w, y+14), lines[i%len(lines)])
	}
	return img
}
