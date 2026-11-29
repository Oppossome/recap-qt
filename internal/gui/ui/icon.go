package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"sync"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"golang.org/x/exp/shiny/iconvg"
)

// iconOversample renders icons at twice their logical size so they stay
// sharp on scaled (HiDPI) outputs; GTK scales them down elsewhere.
const iconOversample = 2

type iconKey struct {
	data *byte
	px   int
	fg   color.NRGBA
}

var (
	iconMu    sync.Mutex
	iconCache = map[iconKey]*gdk.MemoryTexture{}
)

// RasterIcon renders IconVG data (such as golang.org/x/exp/shiny material
// design icons) as an sizePx×sizePx image filled with fg.
func RasterIcon(data []byte, sizePx int, fg color.NRGBA) (*image.RGBA, error) {
	dst := image.NewRGBA(image.Rect(0, 0, sizePx, sizePx))
	var pal iconvg.Palette
	r, g, b, a := fg.RGBA()
	pal[0] = color.RGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: uint8(a >> 8)}
	var z iconvg.Rasterizer
	z.SetDstImage(dst, dst.Bounds(), draw.Over)
	if err := iconvg.Decode(&z, data, &iconvg.DecodeOptions{Palette: &pal}); err != nil {
		return nil, fmt.Errorf("decode icon: %w", err)
	}
	return dst, nil
}

// IconTexture returns a cached texture of the icon at sizePx logical
// pixels. It panics on invalid icon data, which is a programming error:
// icons are compiled-in constants.
func IconTexture(data []byte, sizePx int, fg color.NRGBA) *gdk.MemoryTexture {
	key := iconKey{data: &data[0], px: sizePx, fg: fg}
	iconMu.Lock()
	defer iconMu.Unlock()
	if t, ok := iconCache[key]; ok {
		return t
	}
	img, err := RasterIcon(data, sizePx*iconOversample, fg)
	if err != nil {
		panic(err)
	}
	t := Texture(img)
	iconCache[key] = t
	return t
}

// NewIcon returns a gtk.Image showing the icon at sizePx logical pixels.
func NewIcon(data []byte, sizePx int, fg color.NRGBA) *gtk.Image {
	img := gtk.NewImageFromPaintable(IconTexture(data, sizePx, fg))
	img.SetPixelSize(sizePx)
	return img
}
