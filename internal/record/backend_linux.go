package record

import (
	"context"
	"errors"
	"image"
	"os"
	"strings"
)

// Open prepares a recording backend for this session. screen is the
// bounds of the captured desktop image that s.Region refers to.
func Open(ctx context.Context, s Settings, screen image.Rectangle) (Backend, error) {
	session := strings.ToLower(os.Getenv("XDG_SESSION_TYPE"))
	switch {
	case session == "wayland" || (session == "" && os.Getenv("WAYLAND_DISPLAY") != ""):
		if err := RequireTools("gst-launch-1.0", "ffmpeg"); err != nil {
			return nil, err
		}
		return openPortal(ctx, s, screen)
	case session == "x11" || os.Getenv("DISPLAY") != "":
		if err := RequireTools("ffmpeg"); err != nil {
			return nil, err
		}
		return &x11Backend{display: os.Getenv("DISPLAY"), settings: s}, nil
	default:
		return nil, errors.New("screen recording: no graphical session detected")
	}
}

// x11Backend records with ffmpeg's x11grab.
type x11Backend struct {
	display  string
	settings Settings
}

func (b *x11Backend) StartSegment(ctx context.Context, path string) (Segment, error) {
	return startFFmpeg(ctx, x11Args(b.display, b.settings, path))
}

func (b *x11Backend) Close() error { return nil }
