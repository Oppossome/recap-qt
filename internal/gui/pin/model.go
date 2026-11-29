// Package pin floats a capture above other windows.
package pin

import "image"

// Zoom and opacity limits, in percent.
const (
	zoomMin     = 10
	zoomMax     = 400
	zoomStep    = 10
	opacityMin  = 10
	opacityMax  = 100
	opacityStep = 10
)

// model is a pin's zoom and opacity.
type model struct {
	zoom    int // percent of the image's pixel size
	opacity int // percent
}

func newModel() model { return model{zoom: 100, opacity: 100} }

// zoomBy changes the zoom by steps of 10%, clamped to 10–400%.
func (m *model) zoomBy(steps int) {
	m.zoom = max(zoomMin, min(zoomMax, m.zoom+steps*zoomStep))
}

func (m *model) resetZoom() { m.zoom = 100 }

// opacityBy changes the opacity by steps of 10%, clamped to 10–100%.
func (m *model) opacityBy(steps int) {
	m.setOpacity(m.opacity + steps*opacityStep)
}

func (m *model) setOpacity(p int) {
	m.opacity = max(opacityMin, min(opacityMax, p))
}

// nextOpacity cycles 100 → 80 → 60 → 40 → 20 → 100 for the menu item.
func (m *model) nextOpacity() {
	if m.opacity <= 20 {
		m.opacity = 100
		return
	}
	m.opacity = max(20, (m.opacity-1)/20*20)
}

// imageSize is the image's on-screen size in pixels at the current zoom.
func (m model) imageSize(img image.Point) image.Point {
	return image.Pt(max(1, (img.X*m.zoom+50)/100), max(1, (img.Y*m.zoom+50)/100))
}
