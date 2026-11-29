package capture

import (
	"errors"
	"image"
	"image/draw"
)

// Compose merges per-screen shots into a single image covering the union of
// their bounds. Areas not covered by any screen are left transparent. The
// returned rectangle is the union in global coordinates; the image itself is
// zero-based.
func Compose(shots []Shot) (*image.RGBA, image.Rectangle, error) {
	if len(shots) == 0 {
		return nil, image.Rectangle{}, errors.New("compose: no shots")
	}
	union := shots[0].Bounds
	for _, s := range shots[1:] {
		union = union.Union(s.Bounds)
	}
	if len(shots) == 1 && shots[0].Image.Rect.Min == (image.Point{}) {
		return shots[0].Image, union, nil
	}
	out := image.NewRGBA(image.Rect(0, 0, union.Dx(), union.Dy()))
	for _, s := range shots {
		dst := s.Bounds.Sub(union.Min)
		draw.Draw(out, dst, s.Image, s.Image.Rect.Min, draw.Src)
	}
	return out, union, nil
}
