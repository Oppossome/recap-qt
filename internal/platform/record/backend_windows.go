package record

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os/exec"
)

// SystemAudioSupported reports whether Audio.System can be recorded.
// ffmpeg has no WASAPI loopback capture on Windows, so it cannot.
func SystemAudioSupported() bool { return false }

// Open prepares the gdigrab backend, with the default DirectShow
// microphone when s.Audio.Mic is set.
func Open(ctx context.Context, s Settings, _ image.Rectangle) (Backend, error) {
	if err := RequireTools("ffmpeg"); err != nil {
		return nil, err
	}
	if s.Audio.System {
		return nil, errors.New("recording system audio is not supported on Windows")
	}
	b := &gdiBackend{settings: s}
	if s.Audio.Mic {
		mic, err := defaultDShowMic(ctx)
		if err != nil {
			return nil, err
		}
		b.mic = mic
	}
	return b, nil
}

type gdiBackend struct {
	settings Settings
	mic      string // DirectShow audio device, or "" for no audio
}

func (b *gdiBackend) StartSegment(ctx context.Context, path string) (Segment, error) {
	return startFFmpeg(ctx, gdiArgs(b.settings, b.mic, path))
}

func (b *gdiBackend) Close() error { return nil }

// defaultDShowMic returns the first DirectShow audio capture device, which
// is the system's default microphone.
func defaultDShowMic(ctx context.Context) (string, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-nostdin", "-list_devices", "true", "-f", "dshow", "-i", "dummy")
	cmd.Stderr = &stderr
	// This always fails because "dummy" is not a device; the list is on
	// stderr either way.
	_ = cmd.Run()
	if err := ctx.Err(); err != nil {
		return "", fmt.Errorf("list microphones: %w", err)
	}
	devices := parseDShowAudioDevices(stderr.String())
	if len(devices) == 0 {
		return "", errors.New("no microphone found (ffmpeg lists no DirectShow audio devices)")
	}
	return devices[0], nil
}
