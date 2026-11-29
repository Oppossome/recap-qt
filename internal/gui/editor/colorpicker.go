package editor

import (
	"image"
	"image/color"
	"log/slog"
	"math"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// colorTarget is which colour the picker or swatches edit.
type colorTarget int

const (
	targetForeground colorTarget = iota
	targetBackground
)

// maxRecent is how many recently picked colours are remembered.
const maxRecent = 8

// pickerArea identifies a draggable region of the picker.
type pickerArea int

const (
	areaNone pickerArea = iota
	areaSV
	areaHue
	areaAlpha
)

// Region sizes, in logical pixels.
const (
	pickerWidthDp  = 224
	svHeightDp     = 150
	sliderHeightDp = 14
	hexRowDp       = 30
	recentDp       = 22
	paletteDp      = 20
)

// ColorBinding is the colour a ColorPicker edits. Implementations must be
// comparable: rebinding an equal value keeps an ongoing drag.
type ColorBinding interface {
	Color() color.NRGBA
	SetColor(c color.NRGBA)
	// BeginGesture and EndGesture bracket a drag through the picker, so
	// the whole drag can count as one change.
	BeginGesture()
	EndGesture()
	// AllowNoFill offers the "no fill" swatch.
	AllowNoFill() bool
}

// SimpleColor is a ColorBinding for a plain colour value.
type SimpleColor struct {
	C color.NRGBA
}

// Color implements ColorBinding.
func (s *SimpleColor) Color() color.NRGBA { return s.C }

// SetColor implements ColorBinding.
func (s *SimpleColor) SetColor(c color.NRGBA) { s.C = c }

// BeginGesture implements ColorBinding.
func (*SimpleColor) BeginGesture() {}

// EndGesture implements ColorBinding.
func (*SimpleColor) EndGesture() {}

// AllowNoFill implements ColorBinding.
func (*SimpleColor) AllowNoFill() bool { return false }

// controllerColor binds the picker to the controller's foreground or
// background colour.
type controllerColor struct {
	ctrl   *Controller
	target colorTarget
}

func (c controllerColor) Color() color.NRGBA {
	if c.target == targetBackground {
		return c.ctrl.Background()
	}
	return c.ctrl.Foreground()
}

func (c controllerColor) SetColor(col color.NRGBA) {
	if c.target == targetBackground {
		c.ctrl.SetBackground(col)
	} else {
		c.ctrl.SetForeground(col)
	}
}

func (c controllerColor) BeginGesture()     { c.ctrl.BeginStyleGesture() }
func (c controllerColor) EndGesture()       { c.ctrl.EndStyleGesture() }
func (c controllerColor) AllowNoFill() bool { return c.target == targetBackground }

// pickerModel is the picker's colour state, independent of GTK.
type pickerModel struct {
	binding  ColorBinding
	hsv      HSV
	recent   []color.NRGBA
	dragging pickerArea
}

// bind makes b the edited colour and reports whether it changed. Binding
// the same colour again, as hosts do when they resync after each change,
// leaves an ongoing drag alone.
func (m *pickerModel) bind(b ColorBinding) bool {
	if b == m.binding {
		return false
	}
	m.binding = b
	m.dragging = areaNone
	return true
}

func (m *pickerModel) remember(c color.NRGBA) {
	if c.A == 0 {
		return
	}
	out := []color.NRGBA{c}
	for _, r := range m.recent {
		if r != c && len(out) < maxRecent {
			out = append(out, r)
		}
	}
	m.recent = out
}

// sync loads cur unless the user is mid-drag. The hue is kept when the new
// colour has no hue (grey, black), so dragging to a corner of the square
// does not reset the hue slider.
func (m *pickerModel) sync(cur color.NRGBA) {
	if m.dragging != areaNone || m.hsv.NRGBA() == cur {
		return
	}
	next := ToHSV(cur)
	if next.S == 0 || next.V == 0 {
		next.H = m.hsv.H
	}
	if cur.A == 0 { // "no fill": show an opaque colour to start from
		next = HSV{H: m.hsv.H, S: 1, V: 1, A: 1}
	}
	m.hsv = next
}

// setFrom maps a position, as fractions of the area's width and height,
// to a colour.
func (m *pickerModel) setFrom(area pickerArea, fx, fy float64) {
	fx, fy = clamp01(fx), clamp01(fy)
	switch area {
	case areaSV:
		m.hsv.S = fx
		m.hsv.V = 1 - fy
	case areaHue:
		m.hsv.H = fx * 359.999
	case areaAlpha:
		m.hsv.A = fx
	case areaNone:
	}
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// ColorPicker is the panel with a saturation/value square, hue and
// opacity sliders, a hex field, preset swatches and recently used colours.
// Put Widget in a popover or a box. It is only used on the GTK main thread.
type ColorPicker struct {
	pickerModel
	onChange func()

	box        *gtk.Box
	sv         *gtk.DrawingArea
	hue        *gtk.DrawingArea
	alpha      *gtk.DrawingArea
	preview    *gtk.DrawingArea
	hex        *gtk.Entry
	noFill     *gtk.Button
	recentRow  *gtk.Box
	svSurface  *cairo.Surface
	svHue      float64
	hueSurface *cairo.Surface
}

// NewColorPicker builds a picker. onChange runs after every colour change
// the user makes.
func NewColorPicker(onChange func()) *ColorPicker {
	p := &ColorPicker{onChange: onChange, svHue: -1}
	p.box = gtk.NewBox(gtk.OrientationVertical, 10)
	ui.SetMargins(&p.box.Widget, 10)

	p.sv = p.dragArea(areaSV, svHeightDp, "crosshair", p.drawSV)
	p.hue = p.dragArea(areaHue, sliderHeightDp, "pointer", p.drawHue)
	p.alpha = p.dragArea(areaAlpha, sliderHeightDp, "pointer", p.drawAlpha)
	p.box.Append(p.sv)
	p.box.Append(p.hue)
	p.box.Append(p.alpha)
	p.box.Append(p.hexRow())
	p.box.Append(p.paletteRow())
	p.recentRow = gtk.NewBox(gtk.OrientationHorizontal, 6)
	p.box.Append(p.recentRow)
	return p
}

// Widget is the picker panel.
func (p *ColorPicker) Widget() *gtk.Box { return p.box }

// Bind makes the picker edit b and shows its colour.
func (p *ColorPicker) Bind(b ColorBinding) {
	if p.bind(b) {
		p.hex.RemoveCSSClass("error")
	}
	p.Refresh()
}

// Refresh reloads the bound colour, unless the user is editing it, and
// redraws.
func (p *ColorPicker) Refresh() {
	if p.binding == nil {
		return
	}
	p.sync(p.binding.Color())
	p.noFill.SetVisible(p.binding.AllowNoFill())
	if !p.hex.HasFocus() {
		if want := FormatHex(p.hsv.NRGBA()); p.hex.Text() != want {
			p.hex.SetText(want)
		}
	}
	p.fillRecent()
	for _, a := range []*gtk.DrawingArea{p.sv, p.hue, p.alpha, p.preview} {
		a.QueueDraw()
	}
}

// set applies a colour picked by the user.
func (p *ColorPicker) set(c color.NRGBA) {
	if p.binding == nil {
		return
	}
	p.binding.SetColor(c)
	p.Refresh()
	p.onChange()
}

func (p *ColorPicker) dragArea(area pickerArea, height int, cursor string, draw func(*cairo.Context, int, int)) *gtk.DrawingArea {
	da := gtk.NewDrawingArea()
	da.SetContentWidth(pickerWidthDp)
	da.SetContentHeight(height)
	da.SetCursor(ui.Cursor(cursor))
	da.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) { draw(cr, w, h) })

	var startX, startY float64
	apply := func(x, y float64) {
		p.setFrom(area, x/float64(da.Width()), y/float64(da.Height()))
		p.set(p.hsv.NRGBA())
	}
	drag := gtk.NewGestureDrag()
	drag.ConnectDragBegin(func(x, y float64) {
		if p.binding == nil {
			return
		}
		startX, startY = x, y
		p.dragging = area
		p.binding.BeginGesture()
		apply(x, y)
	})
	drag.ConnectDragUpdate(func(dx, dy float64) {
		if p.dragging == area {
			apply(startX+dx, startY+dy)
		}
	})
	drag.ConnectDragEnd(func(dx, dy float64) {
		if p.dragging != area {
			return
		}
		apply(startX+dx, startY+dy)
		p.binding.EndGesture()
		p.dragging = areaNone
		p.remember(p.hsv.NRGBA())
		p.fillRecent()
	})
	da.AddController(drag)
	return da
}

func (p *ColorPicker) hexRow() gtk.Widgetter {
	p.preview = gtk.NewDrawingArea()
	p.preview.SetContentWidth(hexRowDp)
	p.preview.SetContentHeight(hexRowDp)
	p.preview.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) {
		drawColorSwatch(cr, image.Rect(0, 0, w, h), 6, 5, p.hsv.NRGBA())
	})

	p.hex = gtk.NewEntry()
	p.hex.SetPlaceholderText("#RRGGBB")
	p.hex.SetWidthChars(9)
	p.hex.SetMaxWidthChars(9)
	p.hex.ConnectChanged(func() { p.hex.RemoveCSSClass("error") })
	p.hex.ConnectActivate(func() {
		c, err := ParseHex(p.hex.Text())
		if err != nil {
			p.hex.AddCSSClass("error")
			return
		}
		p.remember(c)
		p.set(c)
	})

	nf := gtk.NewDrawingArea()
	nf.SetContentWidth(hexRowDp - 6)
	nf.SetContentHeight(hexRowDp - 6)
	nf.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) {
		drawNoFill(cr, image.Rect(0, 0, w, h))
	})
	p.noFill = gtk.NewButton()
	p.noFill.SetChild(nf)
	p.noFill.AddCSSClass("flat")
	p.noFill.SetTooltipText("No fill")
	p.noFill.SetHAlign(gtk.AlignEnd)
	p.noFill.SetHExpand(true)
	p.noFill.ConnectClicked(func() {
		if p.binding != nil && p.binding.AllowNoFill() {
			p.set(NoFill)
		}
	})

	row := gtk.NewBox(gtk.OrientationHorizontal, 8)
	row.Append(p.preview)
	row.Append(p.hex)
	row.Append(p.noFill)
	return row
}

// paletteRow builds the row of preset colours.
func (p *ColorPicker) paletteRow() gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.SetHomogeneous(true)
	for _, c := range Palette {
		da := gtk.NewDrawingArea()
		da.SetContentWidth(paletteDp)
		da.SetContentHeight(paletteDp)
		da.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) {
			ui.FillCircle(cr, float64(w)/2, float64(h)/2, float64(min(w, h))/2, c)
		})
		btn := swatchButton(da, FormatHex(c))
		btn.ConnectClicked(func() { p.set(c) })
		row.Append(btn)
	}
	return row
}

// fillRecent rebuilds the row of recently picked colours.
func (p *ColorPicker) fillRecent() {
	for child := p.recentRow.FirstChild(); child != nil; child = p.recentRow.FirstChild() {
		p.recentRow.Remove(child)
	}
	p.recentRow.SetVisible(len(p.recent) > 0)
	for _, c := range p.recent {
		da := gtk.NewDrawingArea()
		da.SetContentWidth(recentDp)
		da.SetContentHeight(recentDp)
		da.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) {
			drawColorSwatch(cr, image.Rect(0, 0, w, h), 4, 4, c)
		})
		btn := swatchButton(da, FormatHex(c))
		btn.ConnectClicked(func() {
			p.remember(c)
			p.set(c)
		})
		p.recentRow.Append(btn)
	}
}

func (p *ColorPicker) drawSV(cr *cairo.Context, w, h int) {
	if p.svSurface == nil || p.svHue != p.hsv.H {
		p.svSurface = ui.Surface(svImage(p.hsv.H))
		p.svHue = p.hsv.H
	}
	ui.PaintSurfaceIn(cr, p.svSurface, image.Rect(0, 0, w, h), 6, cairo.FilterBilinear)
	cx := p.hsv.S * float64(w)
	cy := (1 - p.hsv.V) * float64(h)
	drawMarker(cr, cx, cy, 7)
}

func (p *ColorPicker) drawHue(cr *cairo.Context, w, h int) {
	if p.hueSurface == nil {
		p.hueSurface = ui.Surface(hueImage())
	}
	ui.PaintSurfaceIn(cr, p.hueSurface, image.Rect(0, 0, w, h), float64(h)/2, cairo.FilterBilinear)
	drawMarker(cr, p.hsv.H/360*float64(w), float64(h)/2, float64(h)/2-1)
}

func (p *ColorPicker) drawAlpha(cr *cairo.Context, w, h int) {
	r := image.Rect(0, 0, w, h)
	ui.ClipRRect(cr, r, float64(h)/2)
	drawChecker(cr, r, 5)
	c := p.hsv.NRGBA()
	from, to := c, c
	from.A, to.A = 0, 0xff
	grad, err := ui.LinearGradient(0, 0, float64(w), 0, from, to)
	if err != nil {
		slog.Error("draw opacity slider", "err", err)
		cr.Restore()
		return
	}
	cr.SetSource(grad)
	cr.Paint()
	cr.Restore()
	drawMarker(cr, p.hsv.A*float64(w), float64(h)/2, float64(h)/2-1)
}

// drawMarker draws a white ring with a dark outline, visible on any colour.
func drawMarker(cr *cairo.Context, x, y, radius float64) {
	cr.NewPath()
	cr.Arc(x, y, radius, 0, 2*math.Pi)
	ui.SetColor(cr, color.NRGBA{A: 0x90})
	cr.SetLineWidth(3)
	cr.StrokePreserve()
	ui.SetColor(cr, ui.White)
	cr.SetLineWidth(1.5)
	cr.Stroke()
}

// drawChecker draws a transparency checkerboard over r (callers clip).
func drawChecker(cr *cairo.Context, r image.Rectangle, cell int) {
	light := color.NRGBA{R: 0xcc, G: 0xcc, B: 0xcc, A: 0xff}
	dark := color.NRGBA{R: 0x88, G: 0x88, B: 0x88, A: 0xff}
	ui.FillRect(cr, r, light)
	for y := r.Min.Y; y < r.Max.Y; y += cell {
		for x := r.Min.X; x < r.Max.X; x += cell {
			if ((x-r.Min.X)/cell+(y-r.Min.Y)/cell)%2 == 1 {
				ui.FillRect(cr, image.Rect(x, y, min(x+cell, r.Max.X), min(y+cell, r.Max.Y)), dark)
			}
		}
	}
}

// drawNoFill draws the "no fill" symbol: a white square with a red slash.
func drawNoFill(cr *cairo.Context, r image.Rectangle) {
	ui.FillRRect(cr, r, 4, ui.White)
	const inset = 3
	ui.SetColor(cr, Palette[0])
	cr.SetLineWidth(2)
	cr.MoveTo(float64(r.Max.X-inset), float64(r.Min.Y+inset))
	cr.LineTo(float64(r.Min.X+inset), float64(r.Max.Y-inset))
	cr.Stroke()
}

// svImage renders the saturation (x) × value (y) square for hue h.
func svImage(h float64) *image.RGBA {
	const n = 128
	img := image.NewRGBA(image.Rect(0, 0, n, n))
	for y := range n {
		for x := range n {
			c := HSV{H: h, S: float64(x) / (n - 1), V: 1 - float64(y)/(n-1), A: 1}.NRGBA()
			img.SetRGBA(x, y, color.RGBA{c.R, c.G, c.B, 255})
		}
	}
	return img
}

// hueImage renders the hue spectrum as a 1-pixel-high strip.
func hueImage() *image.RGBA {
	const n = 360
	img := image.NewRGBA(image.Rect(0, 0, n, 1))
	for x := range n {
		c := HSV{H: float64(x), S: 1, V: 1, A: 1}.NRGBA()
		img.SetRGBA(x, 0, color.RGBA{c.R, c.G, c.B, 255})
	}
	return img
}

// drawColorSwatch fills r with c over a transparency checkerboard of the
// given cell size, with rounded corners.
func drawColorSwatch(cr *cairo.Context, r image.Rectangle, radius float64, cell int, c color.NRGBA) {
	ui.ClipRRect(cr, r, radius)
	drawChecker(cr, r, cell)
	ui.FillRect(cr, r, c)
	cr.Restore()
}
