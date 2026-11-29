package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg" // pinned files may be JPEG
	_ "image/png"  // pinned files may be PNG
	"os"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/gui/pin"
	"github.com/Oppossome/goshot/internal/platform/clipboard"
	"github.com/Oppossome/goshot/internal/platform/ocr"
)

// Pinner shows img as a pin. origin is where the image was captured
// (global screen pixels), or nil to centre the pin.
type Pinner func(ctx context.Context, img *image.RGBA, origin *image.Point) error

// pinActions are a pin's menu operations under cfg.
func pinActions(cfg config.Config) pin.Actions {
	a := pin.Actions{Copy: clipboard.WriteImage, Save: saver(cfg)}
	if ocr.RequireTesseract() == nil {
		a.CopyText = ocrStatus(cfg)
	}
	return a
}

// PinLocally returns a Pinner that shows the pin in this process and blocks
// until it is closed. It must run inside ui.Run.
func PinLocally(cfg config.Config) Pinner {
	return func(ctx context.Context, img *image.RGBA, origin *image.Point) error {
		stop := startPopupPlacement()
		defer stop()
		return pin.Show(ctx, img, pin.Options{Origin: origin, Actions: pinActions(cfg)})
	}
}

// CheckImageFile validates that path is a PNG or JPEG image.
func CheckImageFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("open image: %w", err)
	}
	defer func() { _ = f.Close() }()
	_, format, err := image.DecodeConfig(f)
	if err != nil {
		return fmt.Errorf("%s is not a PNG or JPEG image: %w", path, err)
	}
	if format != "png" && format != "jpeg" {
		return fmt.Errorf("%s is a %s image; only PNG and JPEG can be pinned", path, format)
	}
	return nil
}

// LoadImageFile decodes a PNG or JPEG file as RGBA.
func LoadImageFile(path string) (*image.RGBA, error) {
	if err := CheckImageFile(path); err != nil {
		return nil, err
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open image: %w", err)
	}
	defer func() { _ = f.Close() }()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	b := img.Bounds()
	if b.Empty() {
		return nil, errors.New("the image is empty")
	}
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Rect, img, b.Min, draw.Src)
	return rgba, nil
}

// PinFile pins an image file with pinner.
func PinFile(ctx context.Context, path string, pinner Pinner) error {
	img, err := LoadImageFile(path)
	if err != nil {
		return err
	}
	return pinner(ctx, img, nil)
}
