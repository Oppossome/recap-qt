package record

import (
	"context"
	"errors"
	"image"
	"os"

	"github.com/Oppossome/recap-qt/internal/platform/session"
)

// Open prepares a recording backend for this session. screen is the
// bounds of the captured desktop image that s.Region refers to.
func Open(ctx context.Context, s Settings, screen image.Rectangle) (Backend, error) {
	switch session.Detect(os.Getenv) {
	case session.Wayland:
		if err := RequireTools("gst-launch-1.0", "ffmpeg"); err != nil {
			return nil, err
		}
		return openPortal(ctx, s, screen)
	case session.X11:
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

// SystemAudioSupported reports whether Audio.System can be recorded: on
// Linux, through the PulseAudio (or pipewire-pulse) default monitor.
func SystemAudioSupported() bool { return true }
