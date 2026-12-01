package capture

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
)

// Backend names a capture implementation.
type Backend string

// Known backends. Not every backend is available on every platform.
const (
	BackendAuto   Backend = "auto"
	BackendKWin   Backend = "kwin"
	BackendPortal Backend = "portal"
	BackendX11    Backend = "x11"
	BackendGDI    Backend = "gdi"
)

var allBackends = []Backend{BackendAuto, BackendKWin, BackendPortal, BackendX11, BackendGDI}

// ParseBackend validates a user-supplied backend name.
func ParseBackend(s string) (Backend, error) {
	b := Backend(s)
	if !slices.Contains(allBackends, b) {
		return "", fmt.Errorf("unknown capture backend %q (valid: %v)", s, allBackends)
	}
	return b, nil
}

// New opens the requested backend. BackendAuto picks the best backend for the
// current session and may chain fallbacks, each of which is logged when used.
func New(b Backend) (Capturer, error) {
	if b != BackendAuto {
		return open(b)
	}
	chain := autoBackends(getenv)
	if len(chain) == 0 {
		return nil, errors.New("no capture backend available for this session")
	}
	return newFallbackCapturer(chain, open)
}

// fallbackCapturer delegates to the first backend in a chain and moves to the
// next one when the current backend fails with a fallback-worthy error
// (currently: KWin refusing authorization).
type fallbackCapturer struct {
	chain   []Backend
	opener  func(Backend) (Capturer, error)
	current Capturer
}

func newFallbackCapturer(chain []Backend, opener func(Backend) (Capturer, error)) (*fallbackCapturer, error) {
	f := &fallbackCapturer{chain: chain, opener: opener}
	if err := f.advance(nil); err != nil {
		return nil, err
	}
	return f, nil
}

// advance opens the next backend in the chain, logging why it switched.
func (f *fallbackCapturer) advance(reason error) error {
	var errs []error
	if reason != nil {
		errs = append(errs, reason)
	}
	for len(f.chain) > 0 {
		next := f.chain[0]
		f.chain = f.chain[1:]
		c, err := f.opener(next)
		if err != nil {
			slog.Warn("capture backend unavailable", "backend", next, "err", err)
			errs = append(errs, err)
			continue
		}
		if f.current != nil {
			slog.Warn("falling back to another capture backend",
				"from", f.current.Name(), "to", c.Name(), "reason", reason)
			_ = f.current.Close()
		}
		f.current = c
		return nil
	}
	return fmt.Errorf("no working capture backend: %w", errors.Join(errs...))
}

func shouldFallBack(err error) bool {
	return errors.Is(err, ErrKWinNotAuthorized)
}

func (f *fallbackCapturer) Name() string { return f.current.Name() }

func (f *fallbackCapturer) Close() error { return f.current.Close() }

func (f *fallbackCapturer) CaptureScreens(ctx context.Context) ([]Shot, error) {
	for {
		shots, err := f.current.CaptureScreens(ctx)
		if err == nil || !shouldFallBack(err) || len(f.chain) == 0 {
			return shots, err
		}
		if advErr := f.advance(err); advErr != nil {
			return nil, advErr
		}
	}
}

func (f *fallbackCapturer) Windows(ctx context.Context) ([]Window, error) {
	return f.current.Windows(ctx)
}

// AutoChain is the backend chain BackendAuto tries in this session, in
// order. It is empty when no backend fits.
func AutoChain() []Backend { return autoBackends(getenv) }
