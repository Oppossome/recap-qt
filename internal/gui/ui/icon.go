package ui

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"sync"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/iconvg"
)

// iconOversample renders icons at twice their logical size so they stay
// sharp on scaled (HiDPI) outputs.
const iconOversample = 2

type iconKey struct {
	data *byte
	px   int
	fg   color.NRGBA
}

var (
	iconMu    sync.Mutex
	iconCache = map[iconKey]*qt.QIcon{}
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

// Icon returns a cached QIcon of the IconVG data at sizePx logical pixels,
// with a 2x pixmap for HiDPI outputs. It must be called on the main thread.
// It panics on invalid icon data, which is a programming error: icons are
// compiled-in constants.
func Icon(data []byte, sizePx int, fg color.NRGBA) *qt.QIcon {
	key := iconKey{data: &data[0], px: sizePx, fg: fg}
	iconMu.Lock()
	defer iconMu.Unlock()
	if ic, ok := iconCache[key]; ok {
		return ic
	}
	ic := qt.NewQIcon()
	for _, scale := range []int{1, iconOversample} {
		img, err := RasterIcon(data, sizePx*scale, fg)
		if err != nil {
			panic(err)
		}
		pm := Pixmap(img)
		pm.SetDevicePixelRatio(float64(scale))
		ic.AddPixmap(pm)
	}
	iconCache[key] = ic
	return ic
}
