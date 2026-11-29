package record

import (
	"context"
	"image"
)

// Open prepares the gdigrab backend.
func Open(_ context.Context, s Settings, _ image.Rectangle) (Backend, error) {
	if err := RequireTools("ffmpeg"); err != nil {
		return nil, err
	}
	return &gdiBackend{settings: s}, nil
}

type gdiBackend struct{ settings Settings }

func (b *gdiBackend) StartSegment(ctx context.Context, path string) (Segment, error) {
	return startFFmpeg(ctx, gdiArgs(b.settings, path))
}

func (b *gdiBackend) Close() error { return nil }
