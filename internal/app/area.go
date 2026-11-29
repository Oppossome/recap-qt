package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/gui/overlay"
	"github.com/Oppossome/goshot/internal/gui/quickaccess"
	"github.com/Oppossome/goshot/internal/platform/capture"
	"github.com/Oppossome/goshot/internal/platform/clipboard"
	"github.com/Oppossome/goshot/internal/platform/placement"
)

// ErrCancelled is returned when the user cancels an interactive capture.
var ErrCancelled = overlay.ErrCancelled

// CaptureAreaOptions configures an interactive capture.
type CaptureAreaOptions struct {
	Config config.Config
	// NoSave skips saving when committing with Enter, overriding the
	// config; the capture can still be saved from the Quick Access popup.
	NoSave bool
}

// CaptureAreaResult reports what the capture produced.
type CaptureAreaResult struct {
	Path string // empty unless saved
	Rect image.Rectangle
}

// CaptureArea freezes the screen and lets the user select an area or window
// and annotate it in place. Committing with Enter saves, copies and shows
// the Quick Access popup; Ctrl+C only copies and Ctrl+S only saves. It must
// run inside ui.Run because it opens windows.
func CaptureArea(ctx context.Context, opts CaptureAreaOptions) (CaptureAreaResult, error) {
	frozen, err := grab(ctx, opts.Config.Backend, true)
	if err != nil {
		return CaptureAreaResult{}, err
	}
	stop := startPopupPlacement()
	defer stop()

	capt, err := overlay.Capture(ctx, overlay.Input{Image: frozen.image, Windows: frozen.windowRects()})
	if err != nil {
		return CaptureAreaResult{}, err
	}
	path, err := finishCapture(ctx, opts, capt.Image, capt.Action)
	return CaptureAreaResult{Path: path, Rect: capt.Rect}, err
}

// CaptureFullScreen captures every screen without the selection overlay and
// handles it like a committed area capture (save, copy, popup per the
// config). The daemon uses it for the full-screen hotkey and tray item.
func CaptureFullScreen(ctx context.Context, opts CaptureAreaOptions) (CaptureAreaResult, error) {
	frozen, err := grab(ctx, opts.Config.Backend, false)
	if err != nil {
		return CaptureAreaResult{}, err
	}
	stop := startPopupPlacement()
	defer stop()
	path, err := finishCapture(ctx, opts, frozen.image, overlay.Commit)
	return CaptureAreaResult{Path: path, Rect: frozen.image.Rect}, err
}

// startPopupPlacement prepares Quick Access popup positioning and returns
// its cleanup.
func startPopupPlacement() func() {
	stop, err := placement.StartPlacement()
	switch {
	case errors.Is(err, placement.ErrCompositorPlaced):
		slog.Info("this compositor decides where the Quick Access popup appears")
	case err != nil:
		slog.Warn("Quick Access popup positioning unavailable; the compositor will place it", "err", err)
	}
	return func() {
		if err := stop(); err != nil {
			slog.Warn("could not clean up popup positioning", "err", err)
		}
	}
}

// finishCapture saves, copies and shows the popup for img as action and
// the config dictate. It returns the saved path, if any.
func finishCapture(ctx context.Context, opts CaptureAreaOptions, img *image.RGBA, action overlay.Action) (string, error) {
	cfg := opts.Config
	save, copyImg, popup := commitPlan(action, cfg.AfterCapture, opts.NoSave)
	saveImage := saver(cfg)
	var path string
	if save {
		p, err := saveImage(img)
		if err != nil {
			return "", err
		}
		path = p
	}
	if copyImg {
		if err := clipboard.WriteImage(ctx, img); err != nil {
			return path, fmt.Errorf("copy to clipboard: %w", err)
		}
	}
	if !popup {
		return path, nil
	}
	_, err := quickaccess.Show(ctx,
		quickaccess.Item{Image: img, SavedPath: path},
		quickaccess.Options{Timeout: cfg.PopupTimeout.Duration},
		quickaccess.Actions{Copy: clipboard.WriteImage, Save: saveImage})
	return path, err
}

// commitPlan decides what to do with a finished capture. Ctrl+C and Ctrl+S
// do exactly one thing; Enter follows the after-capture settings, with
// noSave (the --no-save flag) overriding saving.
func commitPlan(action overlay.Action, after config.AfterCapture, noSave bool) (save, copyImg, popup bool) {
	switch action {
	case overlay.CopyOnly:
		return false, true, false
	case overlay.SaveOnly:
		return true, false, false
	default:
		return after.Save && !noSave, after.Copy, after.ShowPopup
	}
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
