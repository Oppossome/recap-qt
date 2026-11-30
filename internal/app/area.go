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
	"github.com/Oppossome/goshot/internal/platform/ocr"
	"github.com/Oppossome/goshot/internal/platform/placement"
)

// ErrCancelled is returned when the user cancels an interactive capture.
var ErrCancelled = overlay.ErrCancelled

// CaptureAreaOptions configures an interactive capture.
type CaptureAreaOptions struct {
	Config config.Config
	// ConfigPath, if set, is where Beautify stores the style the user
	// picked, so the next Beautify starts from it.
	ConfigPath string
	// NoSave skips saving when committing with Enter, overriding the
	// config; the capture can still be saved from the Quick Access popup.
	NoSave bool
	// Pin shows pins (Ctrl+P in the overlay, Pin in the popup); nil pins
	// in this process and blocks until the pin closes.
	Pin Pinner
	// OnPopup, if set, is called once the capture is finished and its
	// Quick Access popup is about to show, so the daemon can accept the
	// next capture while the popup stays up.
	OnPopup func()
}

// beginPopup calls onPopup, if set, and reserves the place in the stack
// that the capture's popup keeps across Edit… and Trim…. Release the slot
// when done.
func beginPopup(onPopup func()) *quickaccess.Slot {
	if onPopup != nil {
		onPopup()
	}
	return quickaccess.NewSlot()
}

func (o CaptureAreaOptions) pinner() Pinner {
	if o.Pin != nil {
		return o.Pin
	}
	return PinLocally(o.Config)
}

// CaptureAreaResult reports what the capture produced.
type CaptureAreaResult struct {
	Path string // empty unless saved
	Rect image.Rectangle
}

// CaptureArea opens the capture screen in Screenshot mode: the user selects
// an area or window and annotates it in place. Committing with Enter saves,
// copies and shows the Quick Access popup; Ctrl+C only copies, Ctrl+S only
// saves and Ctrl+P only pins. The user may switch to another mode instead
// (see Interactive). It must run inside ui.Run because it opens windows.
func CaptureArea(ctx context.Context, opts CaptureAreaOptions) (CaptureAreaResult, error) {
	res, err := Interactive(ctx, InteractiveOptions{CaptureAreaOptions: opts, Mode: overlay.ModeScreenshot})
	return CaptureAreaResult{Path: res.Path, Rect: res.Rect}, err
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
	path, err := finishCapture(ctx, opts, frozen.image, nil, frozen.origin, overlay.Commit)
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
// the config dictate, then handles the popup's Copy Text, Pin and
// Edit…. src, when set, is img before its annotations were rendered, so
// Edit… keeps them editable. origin is where img was captured, in global
// screen pixels. It returns the saved path, if any.
func finishCapture(ctx context.Context, opts CaptureAreaOptions, img *image.RGBA, src *editSource, origin image.Point, action overlay.Action) (string, error) {
	cfg := opts.Config
	if action == overlay.PinOnly {
		return "", opts.pinner()(ctx, img, &origin)
	}
	save, copyImg, popup := commitPlan(cfg.AfterCapture, opts.NoSave)
	saveImage := saver(cfg)
	var path string
	if save {
		p, err := saveImage(img)
		if err != nil {
			return "", err
		}
		path = p
	}
	copied := false
	if copyImg {
		if err := clipboard.WriteImage(ctx, img); err != nil {
			return path, fmt.Errorf("copy to clipboard: %w", err)
		}
		copied = true
	}
	if !popup {
		return path, nil
	}
	slot := beginPopup(opts.OnPopup)
	defer slot.Release()
	canOCR := ocr.RequireTesseract() == nil
	for {
		outcome, err := quickaccess.Show(ctx,
			quickaccess.Item{Image: img, SavedPath: path, Copied: copied},
			quickaccess.Options{Slot: slot, Timeout: cfg.PopupTimeout.Duration},
			quickaccess.Actions{
				Copy: func(ctx context.Context, img image.Image) error {
					if err := clipboard.WriteImage(ctx, img); err != nil {
						return err
					}
					copied = true
					return nil
				},
				Save: func(img image.Image) (string, error) {
					p, err := saveImage(img)
					if err == nil {
						path = p
					}
					return p, err
				},
				Reveal:   revealFile,
				DragFile: func() (string, error) { return dragImage(cfg, img) },
				CanOCR:   canOCR,
			})
		if err != nil {
			return path, err
		}
		switch outcome {
		case quickaccess.OCR:
			copied = false // the clipboard now holds the text
			if _, err := copyText(ctx, cfg, img); err != nil && !errors.Is(err, ErrNoText) {
				slog.Error("copy text", "err", err)
				notifyError(ctx, "Could not copy the text", err)
			}
		case quickaccess.Pin:
			return path, opts.pinner()(ctx, img, &origin)
		case quickaccess.Edit:
			out, ok, err := editCapture(ctx, opts, img, src)
			if err != nil {
				return path, err
			}
			if !ok {
				continue // cancelled: back to the popup
			}
			img, src = out, nil // the edited image has its annotations rendered
			if err := updateCapture(ctx, img, path, cfg.AfterCapture.Copy); err != nil {
				return path, err
			}
			// The clipboard holds the edited image only if it was copied again.
			copied = cfg.AfterCapture.Copy
		default:
			return path, nil
		}
	}
}

// updateCapture applies a changed image to what the capture already
// produced: the saved file is replaced atomically, and the image is copied
// again when auto-copy is on.
func updateCapture(ctx context.Context, img *image.RGBA, path string, recopy bool) error {
	if path != "" {
		if err := replaceImage(path, img); err != nil {
			return fmt.Errorf("update saved capture: %w", err)
		}
	}
	if recopy {
		if err := clipboard.WriteImage(ctx, img); err != nil {
			return fmt.Errorf("copy to clipboard: %w", err)
		}
	}
	return nil
}

// commitPlan decides what to do with a committed capture: it follows the
// after-capture settings, with noSave (the --no-save flag) overriding saving.
func commitPlan(after config.AfterCapture, noSave bool) (save, copyImg, popup bool) {
	return after.Save && !noSave, after.Copy, after.ShowPopup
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
