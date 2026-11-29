package tray

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"

	"golang.org/x/image/vector"
)

// iconImage draws goshot's icon: a rounded blue square with a white
// viewfinder ring and a dot, legible at tray sizes.
func iconImage(size int) *image.RGBA {
	s := float32(size)
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	fill := func(c color.RGBA, path func(r *vector.Rasterizer)) {
		r := vector.NewRasterizer(size, size)
		path(r)
		r.Draw(img, img.Rect, image.NewUniform(c), image.Point{})
	}
	fill(color.RGBA{0x3d, 0x8b, 0xff, 0xff}, func(r *vector.Rasterizer) { roundedRect(r, 0, 0, s, s, s*0.22) })
	white := color.RGBA{0xff, 0xff, 0xff, 0xff}
	fill(white, func(r *vector.Rasterizer) {
		circle(r, s/2, s/2, s*0.32, false)
		circle(r, s/2, s/2, s*0.22, true) // hole
	})
	fill(white, func(r *vector.Rasterizer) { circle(r, s/2, s/2, s*0.1, false) })
	return img
}

func roundedRect(r *vector.Rasterizer, x0, y0, x1, y1, rad float32) {
	const steps = 8
	corners := [4][3]float32{{x1 - rad, y0 + rad, -math.Pi / 2}, {x1 - rad, y1 - rad, 0}, {x0 + rad, y1 - rad, math.Pi / 2}, {x0 + rad, y0 + rad, math.Pi}}
	first := true
	for _, c := range corners {
		for i := 0; i <= steps; i++ {
			a := float64(c[2]) + math.Pi/2*float64(i)/steps
			x, y := c[0]+rad*float32(math.Cos(a)), c[1]+rad*float32(math.Sin(a))
			if first {
				r.MoveTo(x, y)
				first = false
			} else {
				r.LineTo(x, y)
			}
		}
	}
	r.ClosePath()
}

// circle adds a circle; reverse winds it the other way to cut a hole.
func circle(r *vector.Rasterizer, cx, cy, rad float32, reverse bool) {
	const n = 48
	for i := 0; i <= n; i++ {
		a := 2 * math.Pi * float64(i) / n
		if reverse {
			a = -a
		}
		x, y := cx+rad*float32(math.Cos(a)), cy+rad*float32(math.Sin(a))
		if i == 0 {
			r.MoveTo(x, y)
		} else {
			r.LineTo(x, y)
		}
	}
	r.ClosePath()
}

// iconPNG returns the icon as PNG bytes (Linux trays).
func iconPNG(size int) ([]byte, error) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, iconImage(size)); err != nil {
		return nil, fmt.Errorf("encode tray icon: %w", err)
	}
	return buf.Bytes(), nil
}

// iconICO wraps PNG-encoded icons of the given sizes in an .ico container
// (Windows trays; PNG entries are supported since Windows Vista).
func iconICO(sizes ...int) ([]byte, error) {
	pngs := make([][]byte, len(sizes))
	for i, s := range sizes {
		data, err := iconPNG(s)
		if err != nil {
			return nil, err
		}
		pngs[i] = data
	}
	var buf bytes.Buffer
	le := binary.LittleEndian
	header := make([]byte, 6)
	le.PutUint16(header[2:], 1) // type: icon
	le.PutUint16(header[4:], uint16(len(sizes)))
	buf.Write(header)
	offset := 6 + 16*len(sizes)
	for i, s := range sizes {
		entry := make([]byte, 16)
		if s < 256 { // 0 means 256
			entry[0], entry[1] = byte(s), byte(s)
		}
		le.PutUint16(entry[4:], 1)  // colour planes
		le.PutUint16(entry[6:], 32) // bits per pixel
		le.PutUint32(entry[8:], uint32(len(pngs[i])))
		le.PutUint32(entry[12:], uint32(offset))
		buf.Write(entry)
		offset += len(pngs[i])
	}
	for _, p := range pngs {
		buf.Write(p)
	}
	return buf.Bytes(), nil
}
