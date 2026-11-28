// Package clipboard places images (and later files) on the system clipboard.
// Gio's clipboard only handles text, so this is implemented per platform.
package clipboard

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
)

func encodePNG(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode clipboard PNG: %w", err)
	}
	return buf.Bytes(), nil
}
