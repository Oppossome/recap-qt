package editor

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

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

// ColorPicker is the popover with a saturation/value square, hue and
// opacity sliders, a hex field and recently used colours.
type ColorPicker struct {
	target        colorTarget
	noFillAllowed bool
	hsv           HSV

	svTag, hueTag, alphaTag int // distinct addresses used as event tags
	dragging                pickerArea

	svImg   paint.ImageOp
	svHue   float64
	svValid bool
	hueImg  paint.ImageOp
	hueOK   bool

	hex       widget.Editor
	hexActive bool // the hex field has keyboard focus
	hexBad    bool

	recent     []color.NRGBA
	recentBtns [maxRecent]widget.Clickable
	noFill     widget.Clickable

	// Pixel sizes from the latest layout, used to map pointer positions.
	width, svHeight int
}

// open prepares the picker to edit target.
func (p *ColorPicker) open(target colorTarget) {
	p.target = target
	p.dragging = areaNone
	p.hexActive = false
	p.hexBad = false
}

// ColorBinding is the colour a ColorPicker edits.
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

// Close ends editing the hex field; call it when the picker is hidden.
func (p *ColorPicker) Close() { p.hexActive = false }

func (p *ColorPicker) remember(c color.NRGBA) {
	if c.A == 0 {
		return
	}
	out := []color.NRGBA{c}
	for _, r := range p.recent {
		if r != c && len(out) < maxRecent {
			out = append(out, r)
		}
	}
	p.recent = out
}

// sync loads the controller's colour unless the user is mid-edit. The hue
// is kept when the new colour has no hue (grey, black), so dragging to a
// corner of the square does not reset the hue slider.
func (p *ColorPicker) sync(b ColorBinding) {
	if p.dragging != areaNone {
		return
	}
	cur := b.Color()
	if p.hsv.NRGBA() != cur {
		next := ToHSV(cur)
		if next.S == 0 || next.V == 0 {
			next.H = p.hsv.H
		}
		if cur.A == 0 { // "no fill": show an opaque colour to start from
			next = HSV{H: p.hsv.H, S: 1, V: 1, A: 1}
		}
		p.hsv = next
	}
	if !p.hexActive {
		if want := FormatHex(p.hsv.NRGBA()); p.hex.Text() != want {
			p.hex.SetText(want)
		}
	}
}

// Update handles picker input.
func (p *ColorPicker) Update(gtx layout.Context, b ColorBinding) {
	p.noFillAllowed = b.AllowNoFill()
	p.sync(b)
	p.updateDrag(gtx, b, &p.svTag, areaSV)
	p.updateDrag(gtx, b, &p.hueTag, areaHue)
	p.updateDrag(gtx, b, &p.alphaTag, areaAlpha)

	for i := range p.recent {
		if p.recentBtns[i].Clicked(gtx) {
			c := p.recent[i]
			b.SetColor(c)
			p.remember(c)
		}
	}
	if p.noFill.Clicked(gtx) && p.noFillAllowed {
		b.SetColor(NoFill)
	}
	p.updateHex(gtx, b)
}

func (p *ColorPicker) updateDrag(gtx layout.Context, b ColorBinding, tag *int, area pickerArea) {
	for {
		ev, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Drag | pointer.Release | pointer.Cancel})
		if !ok {
			return
		}
		pe, ok := ev.(pointer.Event)
		if !ok {
			continue
		}
		switch pe.Kind {
		case pointer.Press:
			p.dragging = area
			p.hexActive = false
			b.BeginGesture()
			p.setFrom(b, area, pe.Position)
		case pointer.Drag:
			if p.dragging == area {
				p.setFrom(b, area, pe.Position)
			}
		case pointer.Release, pointer.Cancel:
			if p.dragging == area {
				if pe.Kind == pointer.Release {
					p.setFrom(b, area, pe.Position)
				}
				b.EndGesture()
				p.dragging = areaNone
				p.remember(p.hsv.NRGBA())
			}
		}
	}
}

// Region sizes, in dp, shared by layout and pointer mapping.
const (
	pickerWidthDp  = 224
	svHeightDp     = 150
	sliderHeightDp = 14
)

// setFrom maps a pointer position (local to the area) to a colour.
func (p *ColorPicker) setFrom(b ColorBinding, area pickerArea, pos f32.Point) {
	w := float64(p.width)
	if w <= 0 {
		return
	}
	fx := clamp01(float64(pos.X) / w)
	switch area {
	case areaSV:
		p.hsv.S = fx
		p.hsv.V = 1 - clamp01(float64(pos.Y)/float64(p.svHeight))
	case areaHue:
		p.hsv.H = fx * 359.999
	case areaAlpha:
		p.hsv.A = fx
	}
	b.SetColor(p.hsv.NRGBA())
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func (p *ColorPicker) updateHex(gtx layout.Context, b ColorBinding) {
	if gtx.Focused(&p.hex) {
		p.hexActive = true
	}
	for {
		ev, ok := p.hex.Update(gtx)
		if !ok {
			break
		}
		switch ev.(type) {
		case widget.ChangeEvent:
			p.hexBad = false
		case widget.SubmitEvent:
			c, err := ParseHex(p.hex.Text())
			if err != nil {
				p.hexBad = true
				continue
			}
			b.SetColor(c)
			p.remember(c)
			p.hexActive = false
		}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Focus: &p.hex, Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			p.hexActive = false
		}
	}
}

// FocusTag returns the hex field while it is being edited, else nil.
func (p *ColorPicker) FocusTag() event.Tag {
	if p.hexActive {
		return &p.hex
	}
	return nil
}

// Layout draws the picker panel at the current offset.
func (p *ColorPicker) Layout(gtx layout.Context, th *material.Theme) layout.Dimensions {
	w := gtx.Dp(pickerWidthDp)
	svH := gtx.Dp(svHeightDp)
	sliderH := gtx.Dp(sliderHeightDp)
	gap := gtx.Dp(10)
	pad := gtx.Dp(10)
	p.width, p.svHeight = w, svH

	macro := op.Record(gtx.Ops)
	y := pad
	stack := func(h int, draw func(r image.Rectangle)) {
		draw(image.Rect(pad, y, pad+w, y+h))
		y += h + gap
	}
	stack(svH, func(r image.Rectangle) { p.layoutSV(gtx, r) })
	stack(sliderH, func(r image.Rectangle) { p.layoutHue(gtx, r) })
	stack(sliderH, func(r image.Rectangle) { p.layoutAlpha(gtx, r) })
	hexH := gtx.Dp(30)
	stack(hexH, func(r image.Rectangle) { p.layoutHexRow(gtx, th, r) })
	if len(p.recent) > 0 {
		stack(gtx.Dp(22), func(r image.Rectangle) { p.layoutRecent(gtx, r) })
	}
	size := image.Pt(w+2*pad, y-gap+pad)
	call := macro.Stop()

	panel := image.Rectangle{Max: size}
	radius := gtx.Dp(10)
	ui.FillRRect(gtx.Ops, panel, radius, toolbarBg)
	paint.FillShape(gtx.Ops, toolbarBorder, clip.Stroke{Path: clip.UniformRRect(panel, radius).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}.Op())
	swallow(gtx, p, clip.UniformRRect(panel, radius))
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

// swallow registers tag over area so pointer presses there do not reach the
// canvas underneath, and drains its events.
func swallow(gtx layout.Context, tag event.Tag, area clip.RRect) {
	st := area.Push(gtx.Ops)
	pointer.CursorDefault.Add(gtx.Ops)
	event.Op(gtx.Ops, tag)
	st.Pop()
	for {
		if _, ok := gtx.Event(pointer.Filter{Target: tag, Kinds: pointer.Press | pointer.Drag | pointer.Release}); !ok {
			return
		}
	}
}

func (p *ColorPicker) layoutSV(gtx layout.Context, r image.Rectangle) {
	if !p.svValid || p.svHue != p.hsv.H {
		p.svImg = paint.NewImageOp(svImage(p.hsv.H))
		p.svHue, p.svValid = p.hsv.H, true
	}
	paintImageIn(gtx, p.svImg, r, gtx.Dp(6))
	dragArea(gtx, &p.svTag, r, pointer.CursorCrosshair)

	cx := r.Min.X + int(p.hsv.S*float64(r.Dx()))
	cy := r.Min.Y + int((1-p.hsv.V)*float64(r.Dy()))
	marker(gtx, image.Pt(cx, cy), gtx.Dp(7))
}

func (p *ColorPicker) layoutHue(gtx layout.Context, r image.Rectangle) {
	if !p.hueOK {
		p.hueImg = paint.NewImageOp(hueImage())
		p.hueOK = true
	}
	paintImageIn(gtx, p.hueImg, r, r.Dy()/2)
	dragArea(gtx, &p.hueTag, r, pointer.CursorPointer)
	marker(gtx, image.Pt(r.Min.X+int(p.hsv.H/360*float64(r.Dx())), r.Min.Y+r.Dy()/2), r.Dy()/2+gtx.Dp(2))
}

func (p *ColorPicker) layoutAlpha(gtx layout.Context, r image.Rectangle) {
	radius := r.Dy() / 2
	cl := clip.UniformRRect(r, radius).Push(gtx.Ops)
	checker(gtx, r, gtx.Dp(5))
	c := p.hsv.NRGBA()
	from, to := c, c
	from.A, to.A = 0, 255
	paint.LinearGradientOp{
		Stop1: f32.Pt(float32(r.Min.X), 0), Color1: from,
		Stop2: f32.Pt(float32(r.Max.X), 0), Color2: to,
	}.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	cl.Pop()
	dragArea(gtx, &p.alphaTag, r, pointer.CursorPointer)
	marker(gtx, image.Pt(r.Min.X+int(p.hsv.A*float64(r.Dx())), r.Min.Y+r.Dy()/2), radius+gtx.Dp(2))
}

func (p *ColorPicker) layoutHexRow(gtx layout.Context, th *material.Theme, r image.Rectangle) {
	// Preview swatch.
	sw := image.Rect(r.Min.X, r.Min.Y, r.Min.X+r.Dy(), r.Max.Y)
	cl := clip.UniformRRect(sw, gtx.Dp(6)).Push(gtx.Ops)
	checker(gtx, sw, gtx.Dp(5))
	ui.FillRect(gtx.Ops, sw, p.hsv.NRGBA())
	cl.Pop()

	// Hex field.
	fieldW := gtx.Dp(110)
	field := image.Rect(sw.Max.X+gtx.Dp(8), r.Min.Y, sw.Max.X+gtx.Dp(8)+fieldW, r.Max.Y)
	border := buttonActive
	switch {
	case p.hexBad:
		border = Palette[0]
	case p.hexActive:
		border = ui.Accent
	}
	ui.FillRRect(gtx.Ops, field, gtx.Dp(6), color.NRGBA{A: 0x40})
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: clip.UniformRRect(field, gtx.Dp(6)).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}.Op())
	p.hex.SingleLine = true
	p.hex.Submit = true
	st := op.Offset(image.Pt(field.Min.X+gtx.Dp(8), field.Min.Y+(field.Dy()-gtx.Dp(18))/2)).Push(gtx.Ops)
	ed := material.Editor(th, &p.hex, "#RRGGBB")
	ed.TextSize = unit.Sp(13)
	ed.Color = ui.Text
	ed.HintColor = ui.TextMuted
	egtx := gtx
	egtx.Constraints = layout.Exact(image.Pt(fieldW-gtx.Dp(16), gtx.Dp(18)))
	ed.Layout(egtx)
	st.Pop()

	// "No fill" (background only).
	if !p.noFillAllowed {
		return
	}
	nf := image.Rect(r.Max.X-r.Dy(), r.Min.Y, r.Max.X, r.Max.Y)
	st = op.Offset(nf.Min).Push(gtx.Ops)
	ngtx := gtx
	ngtx.Constraints = layout.Exact(nf.Size())
	p.noFill.Layout(ngtx, func(gtx layout.Context) layout.Dimensions {
		pointer.CursorPointer.Add(gtx.Ops)
		drawNoFill(gtx, image.Rectangle{Max: nf.Size()}, p.noFill.Hovered())
		return layout.Dimensions{Size: nf.Size()}
	})
	st.Pop()
}

func (p *ColorPicker) layoutRecent(gtx layout.Context, r image.Rectangle) {
	size := r.Dy()
	for i, c := range p.recent {
		x := r.Min.X + i*(size+gtx.Dp(6))
		st := op.Offset(image.Pt(x, r.Min.Y)).Push(gtx.Ops)
		bgtx := gtx
		bgtx.Constraints = layout.Exact(image.Pt(size, size))
		p.recentBtns[i].Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			box := image.Rectangle{Max: image.Pt(size, size)}
			cl := clip.UniformRRect(box, gtx.Dp(4)).Push(gtx.Ops)
			checker(gtx, box, gtx.Dp(4))
			ui.FillRect(gtx.Ops, box, c)
			cl.Pop()
			if p.recentBtns[i].Hovered() {
				ui.StrokeRect(gtx.Ops, box, max(1, gtx.Dp(1)), ui.Text)
			}
			return layout.Dimensions{Size: box.Max}
		})
		st.Pop()
	}
}

// paintImageIn draws img stretched over r with rounded corners.
func paintImageIn(gtx layout.Context, img paint.ImageOp, r image.Rectangle, radius int) {
	cl := clip.UniformRRect(r, radius).Push(gtx.Ops)
	sz := img.Size()
	aff := f32.Affine2D{}.
		Scale(f32.Point{}, f32.Pt(float32(r.Dx())/float32(sz.X), float32(r.Dy())/float32(sz.Y))).
		Offset(f32.Pt(float32(r.Min.X), float32(r.Min.Y)))
	st := op.Affine(aff).Push(gtx.Ops)
	img.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	cl.Pop()
}

// dragArea registers tag as the pointer target over r.
func dragArea(gtx layout.Context, tag event.Tag, r image.Rectangle, cursor pointer.Cursor) {
	st := op.Offset(r.Min).Push(gtx.Ops)
	area := clip.Rect(image.Rectangle{Max: r.Size()}).Push(gtx.Ops)
	cursor.Add(gtx.Ops)
	event.Op(gtx.Ops, tag)
	area.Pop()
	st.Pop()
}

// marker draws a white ring with a dark outline, visible on any colour.
func marker(gtx layout.Context, c image.Point, radius int) {
	outer := image.Rect(c.X-radius, c.Y-radius, c.X+radius, c.Y+radius)
	w := float32(max(1, gtx.Dp(1)))
	paint.FillShape(gtx.Ops, color.NRGBA{A: 0x90}, clip.Stroke{Path: clip.Ellipse(outer).Path(gtx.Ops), Width: 3 * w}.Op())
	paint.FillShape(gtx.Ops, ui.Text, clip.Stroke{Path: clip.Ellipse(outer).Path(gtx.Ops), Width: 1.5 * w}.Op())
}

// checker draws a transparency checkerboard over r (callers clip).
func checker(gtx layout.Context, r image.Rectangle, cell int) {
	light := color.NRGBA{R: 0xcc, G: 0xcc, B: 0xcc, A: 0xff}
	dark := color.NRGBA{R: 0x88, G: 0x88, B: 0x88, A: 0xff}
	ui.FillRect(gtx.Ops, r, light)
	for y := r.Min.Y; y < r.Max.Y; y += cell {
		for x := r.Min.X; x < r.Max.X; x += cell {
			if ((x-r.Min.X)/cell+(y-r.Min.Y)/cell)%2 == 1 {
				ui.FillRect(gtx.Ops, image.Rect(x, y, min(x+cell, r.Max.X), min(y+cell, r.Max.Y)), dark)
			}
		}
	}
}

// drawNoFill draws the "no fill" symbol: a white square with a red slash.
func drawNoFill(gtx layout.Context, r image.Rectangle, hovered bool) {
	radius := gtx.Dp(4)
	ui.FillRRect(gtx.Ops, r, radius, ui.Text)
	var path clip.Path
	path.Begin(gtx.Ops)
	inset := float32(gtx.Dp(3))
	path.MoveTo(f32.Pt(float32(r.Max.X)-inset, float32(r.Min.Y)+inset))
	path.LineTo(f32.Pt(float32(r.Min.X)+inset, float32(r.Max.Y)-inset))
	paint.FillShape(gtx.Ops, Palette[0], clip.Stroke{Path: path.End(), Width: float32(max(2, gtx.Dp(2)))}.Op())
	if hovered {
		ui.StrokeRect(gtx.Ops, r, max(1, gtx.Dp(1)), ui.Accent)
	}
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
