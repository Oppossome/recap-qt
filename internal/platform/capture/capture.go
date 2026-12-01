// Package capture grabs screen contents through a platform-specific backend.
package capture

import (
	"context"
	"errors"
	"image"
)

// ErrUnsupported is returned when a backend cannot perform an operation.
var ErrUnsupported = errors.New("operation not supported by capture backend")

// Shot is the captured content of one screen (or of the whole desktop when a
// backend cannot capture screens individually).
type Shot struct {
	// Name identifies the screen (e.g. "DP-1"); empty for whole-desktop shots.
	Name string
	// Bounds is the area in global desktop pixel coordinates that Image covers.
	// Image bounds always start at (0,0) and have the same size as Bounds.
	Bounds image.Rectangle
	Image  *image.RGBA
}

// Window describes a top-level window that can be snapped to in window mode.
type Window struct {
	ID     uint64
	Title  string
	AppID  string
	Bounds image.Rectangle // global desktop pixel coordinates
}

// Capturer is implemented by every capture backend.
type Capturer interface {
	// Name is a short identifier used for logging and the --backend flag.
	Name() string
	// CaptureScreens grabs every screen. The result is never empty on success.
	CaptureScreens(ctx context.Context) ([]Shot, error)
	// Windows lists visible windows in stacking order, topmost first.
	// Backends without window geometry return ErrUnsupported.
	Windows(ctx context.Context) ([]Window, error)
	// Close releases backend resources.
	Close() error
}

// ErrKWinNotAuthorized is returned when KWin refuses the screenshot because
// recap-qt's .desktop file does not declare the restricted interface.
var ErrKWinNotAuthorized = errors.New("kwin refused screenshot: recap-qt is not authorized (install its .desktop file with X-KDE-DBUS-Restricted-Interfaces=org.kde.KWin.ScreenShot2)")
