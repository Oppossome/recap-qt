package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"log/slog"
	"time"

	"github.com/Oppossome/goshot/internal/capture"
	"github.com/Oppossome/goshot/internal/clipboard"
	"github.com/Oppossome/goshot/internal/output"
	"github.com/Oppossome/goshot/internal/overlay"
	"github.com/Oppossome/goshot/internal/quickaccess"
	"github.com/Oppossome/goshot/internal/winutil"
)

// ErrCancelled is returned when the user cancels an interactive capture.
var ErrCancelled = overlay.ErrCancelled

// CaptureAreaOptions configures an interactive capture.
type CaptureAreaOptions struct {
	Backend capture.Backend
	// NoSave skips saving the capture automatically; it can still be saved
	// from the Quick Access popup.
	NoSave    bool
	Clipboard bool
	// PopupTimeout is how long the Quick Access popup stays open.
	PopupTimeout time.Duration
}

// CaptureAreaResult reports what the capture produced.
type CaptureAreaResult struct {
	Path string // empty unless saved automatically
	Rect image.Rectangle
}

// CaptureArea freezes the screen, lets the user select an area or window,
// then saves/copies it and shows the Quick Access popup. It must run inside
// ui.Run because it opens windows.
func CaptureArea(ctx context.Context, opts CaptureAreaOptions) (CaptureAreaResult, error) {
	frozen, err := grab(ctx, opts.Backend, true)
	if err != nil {
		return CaptureAreaResult{}, err
	}

	stopPlacement, err := winutil.StartPlacement()
	switch {
	case errors.Is(err, winutil.ErrCompositorPlaced):
		slog.Info("this compositor decides where the Quick Access popup appears")
	case err != nil:
		slog.Warn("Quick Access popup positioning unavailable; the compositor will place it", "err", err)
	}
	defer func() {
		if err := stopPlacement(); err != nil {
			slog.Warn("could not clean up popup positioning", "err", err)
		}
	}()

	rect, err := overlay.Select(ctx, overlay.Input{Image: frozen.image, Windows: frozen.windowRects()})
	if err != nil {
		return CaptureAreaResult{}, err
	}
	crop := cropRGBA(frozen.image, rect)

	result := CaptureAreaResult{Rect: rect}
	if !opts.NoSave {
		path, err := saveDefault(crop)
		if err != nil {
			return result, err
		}
		result.Path = path
	}
	if opts.Clipboard {
		if err := clipboard.WriteImage(ctx, crop); err != nil {
			return result, fmt.Errorf("copy to clipboard: %w", err)
		}
	}

	err = quickaccess.Show(ctx,
		quickaccess.Item{Image: crop, SavedPath: result.Path},
		quickaccess.Options{Timeout: opts.PopupTimeout},
		quickaccess.Actions{
			Copy: func(ctx context.Context, img image.Image) error { return clipboard.WriteImage(ctx, img) },
			Save: saveDefault,
		})
	return result, err
}

// frozenScreen is a composed capture of every screen plus snappable windows.
type frozenScreen struct {
	image   *image.RGBA
	origin  image.Point // global coordinate of image pixel (0,0)
	windows []capture.Window
	backend string
}

// windowRects converts window bounds to image pixel coordinates.
func (f frozenScreen) windowRects() []image.Rectangle {
	rects := make([]image.Rectangle, 0, len(f.windows))
	for _, w := range f.windows {
		rects = append(rects, w.Bounds.Sub(f.origin))
	}
	return rects
}

// grab captures every screen; with listWindows it also collects snappable
// windows.
func grab(ctx context.Context, backend capture.Backend, listWindows bool) (frozenScreen, error) {
	capturer, err := capture.New(backend)
	if err != nil {
		return frozenScreen{}, fmt.Errorf("open capture backend: %w", err)
	}
	defer func() { _ = capturer.Close() }()

	shots, err := capturer.CaptureScreens(ctx)
	if err != nil {
		return frozenScreen{}, fmt.Errorf("capture screens: %w", err)
	}
	img, union, err := capture.Compose(shots)
	if err != nil {
		return frozenScreen{}, err
	}
	var windows []capture.Window
	if listWindows {
		windows, err = capturer.Windows(ctx)
	}
	switch {
	case errors.Is(err, capture.ErrUnsupported):
		slog.Debug("window snapping unavailable with this backend", "backend", capturer.Name())
	case err != nil:
		slog.Warn("could not list windows; window snapping disabled", "err", err)
	}
	slog.Debug("captured", "backend", capturer.Name(), "screens", len(shots), "bounds", union, "windows", len(windows))
	return frozenScreen{image: img, origin: union.Min, windows: windows, backend: capturer.Name()}, nil
}

func cropRGBA(src *image.RGBA, r image.Rectangle) *image.RGBA {
	r = r.Intersect(src.Rect)
	out := image.NewRGBA(image.Rect(0, 0, r.Dx(), r.Dy()))
	draw.Draw(out, out.Rect, src, r.Min, draw.Src)
	return out
}

// saveDefault writes img to the default screenshot folder.
func saveDefault(img image.Image) (string, error) {
	path, err := resolveOutputPath("", time.Now())
	if err != nil {
		return "", err
	}
	if err := output.Save(path, img); err != nil {
		return "", err
	}
	return path, nil
}
