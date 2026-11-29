// Package beautify is the window that puts a screenshot on a background
// (see internal/beautify for the image operations).
package beautify

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"math"
	"path/filepath"
	"sync"

	"gioui.org/app"
	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/io/pointer"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	xdraw "golang.org/x/image/draw"

	"github.com/Oppossome/goshot/internal/beautify"
	"github.com/Oppossome/goshot/internal/gui/editor"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

// WindowTitle identifies the beautify window.
const WindowTitle = "goshot beautify"

// Actions performs Copy and Save on the beautified image.
type Actions struct {
	Copy func(ctx context.Context, img image.Image) error
	// Save writes the image and returns the path it was written to.
	Save func(img image.Image) (string, error)
}

// Slider ranges, in full-size pixels.
const (
	maxPaddingUI = 256
	maxRadiusUI  = 64
	maxShadowUI  = 96
	previewMax   = 1000 // longest side of the pre-scaled preview source
	panelWidthDp = 300
)

var (
	windowBg     = color.NRGBA{R: 0x14, G: 0x15, B: 0x18, A: 0xff}
	panelBg      = color.NRGBA{R: 0x1f, G: 0x21, B: 0x26, A: 0xff}
	headingColor = color.NRGBA{R: 0x8f, G: 0xb8, B: 0xff, A: 0xff}
	errorColor   = color.NRGBA{R: 0xff, G: 0x6b, B: 0x60, A: 0xff}
	chipBg       = color.NRGBA{R: 0x2a, G: 0x2d, B: 0x33, A: 0xff}
)

// Show opens the beautify window for img starting from initial. It blocks
// until the window closes. ok is true when the user pressed Done; the
// returned style and image are then the result.
func Show(ctx context.Context, img *image.RGBA, initial beautify.Style, actions Actions) (beautify.Style, *image.RGBA, bool, error) {
	if img == nil || img.Rect.Empty() {
		return beautify.Style{}, nil, false, errors.New("beautify: no image")
	}
	if err := initial.Validate(); err != nil {
		return beautify.Style{}, nil, false, fmt.Errorf("beautify: starting style: %w", err)
	}
	w := new(app.Window)
	w.Option(app.Title(WindowTitle), app.Size(1100, 680), app.MinSize(760, 480))
	stop := context.AfterFunc(ctx, w.Invalidate)
	defer stop()

	b := newBeautifyUI(ctx, img, initial, actions, w.Invalidate)
	var (
		ops     op.Ops
		closing bool
	)
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			b.wait()
			if e.Err != nil {
				return beautify.Style{}, nil, false, fmt.Errorf("beautify window: %w", e.Err)
			}
			if b.result == nil {
				return beautify.Style{}, nil, false, nil
			}
			return b.style, b.result, true, nil
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			done := b.layout(gtx)
			e.Frame(gtx.Ops)
			if (done || ctx.Err() != nil) && !closing {
				closing = true
				w.Perform(system.ActionClose)
			}
		}
	}
}

type beautifyUI struct {
	ctx     context.Context
	img     *image.RGBA
	actions Actions
	th      *material.Theme
	style   beautify.Style
	focused bool

	// The preview renders a downscaled copy with a proportionally scaled
	// style, and only when the style changes.
	small        *image.RGBA
	smallScale   float64
	preview      paint.ImageOp
	previewSize  image.Point
	previewStyle beautify.Style
	previewOK    bool

	presets      []widget.Clickable
	custom       widget.Clickable
	pickerOpen   bool
	picker       editor.ColorPicker
	customColor  editor.SimpleColor
	angle        widget.Float
	padding      widget.Float
	radius       widget.Float
	shadow       widget.Float
	aspects      []widget.Clickable
	copyBtn      widget.Clickable
	saveBtn      widget.Clickable
	doneBtn      widget.Clickable
	cancelBtn    widget.Clickable
	controls     widget.List
	errText      string
	result       *image.RGBA
	invalidate   func()
	tasks        sync.WaitGroup
	mu           sync.Mutex
	busy         bool
	status       string
	maxRadiusPix int
}

func newBeautifyUI(ctx context.Context, img *image.RGBA, initial beautify.Style, actions Actions, invalidate func()) *beautifyUI {
	b := &beautifyUI{
		ctx:          ctx,
		img:          img,
		actions:      actions,
		th:           ui.NewTheme(),
		style:        initial,
		presets:      make([]widget.Clickable, len(beautify.Presets)),
		aspects:      make([]widget.Clickable, len(beautify.Aspects)),
		invalidate:   invalidate,
		maxRadiusPix: min(maxRadiusUI, min(img.Rect.Dx(), img.Rect.Dy())/2),
	}
	b.controls.Axis = layout.Vertical
	b.small, b.smallScale = downscale(img, previewMax)
	if s, ok := initial.Background.(beautify.Solid); ok {
		b.customColor.C = s.Color
	} else {
		b.customColor.C = color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xff}
	}
	b.style.CornerRadius = min(b.style.CornerRadius, b.maxRadiusPix)
	b.syncSliders()
	return b
}

// downscale returns img fitted within max×max pixels and the scale used.
func downscale(img *image.RGBA, maxSide int) (*image.RGBA, float64) {
	b := img.Rect
	scale := math.Min(1, float64(maxSide)/float64(max(b.Dx(), b.Dy())))
	if scale == 1 {
		return img, 1
	}
	w, h := max(1, int(float64(b.Dx())*scale+0.5)), max(1, int(float64(b.Dy())*scale+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Rect, img, b, xdraw.Src, nil)
	return dst, float64(w) / float64(b.Dx())
}

func (b *beautifyUI) wait() { b.tasks.Wait() }

// syncSliders shows the style's values on the sliders.
func (b *beautifyUI) syncSliders() {
	if g, ok := b.style.Background.(beautify.Gradient); ok {
		b.angle.Value = float32(math.Mod(math.Mod(g.AngleDeg, 360)+360, 360) / 360)
	}
	b.padding.Value = float32(min(b.style.Padding, maxPaddingUI)) / maxPaddingUI
	if b.maxRadiusPix > 0 {
		b.radius.Value = float32(b.style.CornerRadius) / float32(b.maxRadiusPix)
	}
	b.shadow.Value = float32(min(b.style.Shadow.Blur, maxShadowUI)) / maxShadowUI
	if b.style.Shadow.IsZero() {
		b.shadow.Value = 0
	}
}

// update applies control changes to the style.
func (b *beautifyUI) update(gtx layout.Context) {
	for i := range b.presets {
		if b.presets[i].Clicked(gtx) {
			b.style.Background = beautify.Presets[i].Background
			b.pickerOpen = false
			b.syncSliders()
		}
	}
	if b.custom.Clicked(gtx) {
		b.pickerOpen = !b.pickerOpen
		b.style.Background = beautify.Solid{Color: b.customColor.C}
	}
	if b.pickerOpen {
		b.picker.Update(gtx, &b.customColor)
		b.customColor.C.A = 0xff // backgrounds are opaque
		b.style.Background = beautify.Solid{Color: b.customColor.C}
	} else {
		b.picker.Close()
	}
	if b.angle.Update(gtx) {
		if g, ok := b.style.Background.(beautify.Gradient); ok {
			g.AngleDeg = math.Round(float64(b.angle.Value) * 360)
			b.style.Background = g
		}
	}
	if b.padding.Update(gtx) {
		b.style.Padding = int(math.Round(float64(b.padding.Value) * maxPaddingUI))
	}
	if b.radius.Update(gtx) {
		b.style.CornerRadius = int(math.Round(float64(b.radius.Value) * float64(b.maxRadiusPix)))
	}
	if b.shadow.Update(gtx) {
		blur := int(math.Round(float64(b.shadow.Value) * maxShadowUI))
		if blur == 0 {
			b.style.Shadow = beautify.Shadow{}
		} else {
			b.style.Shadow = beautify.Shadow{Blur: blur, OffsetY: blur * 3 / 8, Opacity: beautify.DefaultShadow.Opacity}
		}
	}
	for i := range b.aspects {
		if b.aspects[i].Clicked(gtx) {
			b.style.Aspect = beautify.Aspects[i]
		}
	}
}

// layout draws the window and reports whether it should close.
func (b *beautifyUI) layout(gtx layout.Context) bool {
	if b.handleKeys(gtx) {
		return true
	}
	b.update(gtx)
	if b.copyBtn.Clicked(gtx) {
		s := b.style
		b.run(func() (string, error) { return b.copy(s) })
	}
	if b.saveBtn.Clicked(gtx) {
		s := b.style
		b.run(func() (string, error) { return b.save(s) })
	}
	if b.cancelBtn.Clicked(gtx) {
		return true
	}
	if b.doneBtn.Clicked(gtx) && b.finish() {
		return true
	}
	b.refreshPreview()

	paint.FillShape(gtx.Ops, windowBg, clip.Rect{Max: gtx.Constraints.Max}.Op())
	layout.Flex{}.Layout(gtx,
		layout.Flexed(1, b.layoutPreview),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints = layout.Exact(image.Pt(gtx.Dp(panelWidthDp), gtx.Constraints.Max.Y))
			paint.FillShape(gtx.Ops, panelBg, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Flexed(1, b.layoutControls),
				layout.Rigid(b.layoutFooter),
			)
		}),
	)
	return false
}

func (b *beautifyUI) handleKeys(gtx layout.Context) bool {
	area := clip.Rect{Max: gtx.Constraints.Max}.Push(gtx.Ops)
	event.Op(gtx.Ops, b)
	area.Pop()
	if !b.focused {
		gtx.Execute(key.FocusCmd{Tag: b})
		b.focused = true
	}
	for {
		ev, ok := gtx.Event(
			key.FocusFilter{Target: b},
			key.Filter{Focus: b, Name: key.NameEscape},
			key.Filter{Focus: b, Name: key.NameReturn},
			key.Filter{Focus: b, Name: "C", Required: key.ModShortcut},
			key.Filter{Focus: b, Name: "S", Required: key.ModShortcut},
			pointer.Filter{Target: b, Kinds: pointer.Press},
		)
		if !ok {
			return false
		}
		switch e := ev.(type) {
		case pointer.Event:
			// Clicking the preview takes focus back from the hex field.
			gtx.Execute(key.FocusCmd{Tag: b})
		case key.Event:
			if e.State != key.Press {
				continue
			}
			switch e.Name {
			case key.NameEscape:
				if b.pickerOpen {
					b.pickerOpen = false
					continue
				}
				return true
			case key.NameReturn:
				if b.finish() {
					return true
				}
			case "C":
				s := b.style
				b.run(func() (string, error) { return b.copy(s) })
			case "S":
				s := b.style
				b.run(func() (string, error) { return b.save(s) })
			}
		}
	}
}

// refreshPreview re-renders the preview when the style changed.
func (b *beautifyUI) refreshPreview() {
	if b.previewOK && stylesEqual(b.previewStyle, b.style) {
		return
	}
	s := b.style.Scaled(b.smallScale)
	s.CornerRadius = min(s.CornerRadius, min(b.small.Rect.Dx(), b.small.Rect.Dy())/2)
	out, err := beautify.Apply(b.small, s)
	if err != nil {
		b.errText = err.Error()
		return
	}
	b.errText = ""
	b.preview = paint.NewImageOp(out)
	b.previewSize = out.Rect.Size()
	b.previewStyle, b.previewOK = b.style, true
}

func stylesEqual(a, b beautify.Style) bool {
	return a.Padding == b.Padding && a.CornerRadius == b.CornerRadius && a.Shadow == b.Shadow &&
		a.Aspect == b.Aspect && a.Background.String() == b.Background.String()
}

// finish renders the full-size result; it reports whether that worked.
func (b *beautifyUI) finish() bool {
	out, err := beautify.Apply(b.img, b.style)
	if err != nil {
		b.errText = err.Error()
		return false
	}
	b.result = out
	return true
}

func (b *beautifyUI) copy(s beautify.Style) (string, error) {
	out, err := beautify.Apply(b.img, s)
	if err != nil {
		return "", err
	}
	if err := b.actions.Copy(b.ctx, out); err != nil {
		return "", err
	}
	return "Copied to clipboard", nil
}

func (b *beautifyUI) save(s beautify.Style) (string, error) {
	out, err := beautify.Apply(b.img, s)
	if err != nil {
		return "", err
	}
	path, err := b.actions.Save(out)
	if err != nil {
		return "", err
	}
	return "Saved " + filepath.Base(path), nil
}

// run executes fn off the UI goroutine and shows its outcome.
func (b *beautifyUI) run(fn func() (string, error)) {
	b.mu.Lock()
	if b.busy {
		b.mu.Unlock()
		return
	}
	b.busy, b.status = true, "Working…"
	b.mu.Unlock()
	b.tasks.Add(1)
	go func() {
		defer b.tasks.Done()
		msg, err := fn()
		if err != nil {
			slog.Error("beautify action failed", "err", err)
			msg = "Error: " + err.Error()
		}
		b.mu.Lock()
		b.busy, b.status = false, msg
		b.mu.Unlock()
		b.invalidate()
	}()
}

func (b *beautifyUI) layoutPreview(gtx layout.Context) layout.Dimensions {
	size := gtx.Constraints.Max
	if b.previewSize == (image.Point{}) {
		return layout.Dimensions{Size: size}
	}
	area := image.Rectangle{Max: size}.Inset(gtx.Dp(24))
	scale := math.Min(1, math.Min(float64(area.Dx())/float64(b.previewSize.X), float64(area.Dy())/float64(b.previewSize.Y)))
	w, h := int(float64(b.previewSize.X)*scale), int(float64(b.previewSize.Y)*scale)
	at := image.Pt(area.Min.X+(area.Dx()-w)/2, area.Min.Y+(area.Dy()-h)/2)
	aff := f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(float32(scale), float32(scale))).Offset(f32.Pt(float32(at.X), float32(at.Y)))
	st := op.Affine(aff).Push(gtx.Ops)
	b.preview.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	return layout.Dimensions{Size: size}
}

func (b *beautifyUI) layoutControls(gtx layout.Context) layout.Dimensions {
	sections := []layout.Widget{
		b.heading("Background"),
		b.layoutSwatches,
	}
	if b.pickerOpen {
		sections = append(sections, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return b.picker.Layout(gtx, b.th)
			})
		})
	}
	if g, ok := b.style.Background.(beautify.Gradient); ok {
		sections = append(sections, b.slider("Gradient angle", fmt.Sprintf("%.0f°", g.AngleDeg), &b.angle))
	}
	shadow := "off"
	if !b.style.Shadow.IsZero() {
		shadow = fmt.Sprintf("%d px", b.style.Shadow.Blur)
	}
	sections = append(sections,
		b.heading("Layout"),
		b.slider("Padding", fmt.Sprintf("%d px", b.style.Padding), &b.padding),
		b.slider("Corner radius", fmt.Sprintf("%d px", b.style.CornerRadius), &b.radius),
		b.slider("Shadow", shadow, &b.shadow),
		b.heading("Aspect ratio"),
		b.layoutAspects,
	)
	return material.List(b.th, &b.controls).Layout(gtx, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(18), Right: unit.Dp(18)}.Layout(gtx, sections[i])
	})
}

func (b *beautifyUI) heading(text string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(18), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(b.th, unit.Sp(14), text)
			l.Color = headingColor
			return l.Layout(gtx)
		})
	}
}

// layoutSwatches draws the preset backgrounds and the custom colour.
func (b *beautifyUI) layoutSwatches(gtx layout.Context) layout.Dimensions {
	side, gap := gtx.Dp(30), gtx.Dp(8)
	perRow := max(1, (gtx.Constraints.Max.X+gap)/(side+gap))
	n := len(b.presets) + 1
	current := b.style.Background.String()
	for i := range n {
		at := image.Pt((i%perRow)*(side+gap), (i/perRow)*(side+gap))
		st := op.Offset(at).Push(gtx.Ops)
		sgtx := gtx
		sgtx.Constraints = layout.Exact(image.Pt(side, side))
		if i < len(b.presets) {
			bg := beautify.Presets[i].Background
			b.presets[i].Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
				return b.swatch(gtx, side, bg, bg.String() == current && !b.pickerOpen)
			})
		} else {
			bg := beautify.Solid{Color: b.customColor.C}
			b.custom.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
				dims := b.swatch(gtx, side, bg, b.pickerOpen)
				// A "+" marks the custom colour swatch.
				c := side / 2
				ui.FillRect(gtx.Ops, image.Rect(c-gtx.Dp(5), c-1, c+gtx.Dp(5), c+1), ui.Text)
				ui.FillRect(gtx.Ops, image.Rect(c-1, c-gtx.Dp(5), c+1, c+gtx.Dp(5)), ui.Text)
				return dims
			})
		}
		st.Pop()
	}
	rows := (n + perRow - 1) / perRow
	return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, rows*(side+gap)-gap)}
}

func (b *beautifyUI) swatch(gtx layout.Context, side int, bg beautify.Background, selected bool) layout.Dimensions {
	pointer.CursorPointer.Add(gtx.Ops)
	r := image.Rectangle{Max: image.Pt(side, side)}
	radius := gtx.Dp(6)
	cl := clip.UniformRRect(r, radius).Push(gtx.Ops)
	switch bg := bg.(type) {
	case beautify.Gradient:
		paint.LinearGradientOp{Stop1: f32.Pt(0, 0), Color1: bg.From, Stop2: f32.Pt(float32(side), float32(side)), Color2: bg.To}.Add(gtx.Ops)
		paint.PaintOp{}.Add(gtx.Ops)
	case beautify.Solid:
		ui.FillRect(gtx.Ops, r, bg.Color)
	default:
		ui.FillRect(gtx.Ops, r, chipBg)
	}
	cl.Pop()
	if selected {
		w := max(2, gtx.Dp(2))
		paint.FillShape(gtx.Ops, ui.Accent, clip.Stroke{Path: clip.UniformRRect(r, radius).Path(gtx.Ops), Width: float32(w)}.Op())
	}
	return layout.Dimensions{Size: r.Max}
}

// slider draws a labelled slider with its current value.
func (b *beautifyUI) slider(label, value string, f *widget.Float) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Spacing: layout.SpaceBetween}.Layout(gtx,
						layout.Rigid(material.Body2(b.th, label).Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							l := material.Body2(b.th, value)
							l.Color = ui.TextMuted
							return l.Layout(gtx)
						}),
					)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					s := material.Slider(b.th, f)
					s.Color = ui.Accent
					return s.Layout(gtx)
				}),
			)
		})
	}
}

func (b *beautifyUI) layoutAspects(gtx layout.Context) layout.Dimensions {
	children := make([]layout.FlexChild, len(b.aspects))
	for i, a := range beautify.Aspects {
		children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				btn := material.Button(b.th, &b.aspects[i], aspectLabel(a))
				btn.TextSize = unit.Sp(13)
				btn.Inset = layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6), Left: unit.Dp(10), Right: unit.Dp(10)}
				btn.Background = chipBg
				if b.style.Aspect == a {
					btn.Background = ui.Accent
				}
				return btn.Layout(gtx)
			})
		})
	}
	return layout.Flex{}.Layout(gtx, children...)
}

func aspectLabel(a beautify.Aspect) string {
	if a == beautify.AspectAuto {
		return "Auto"
	}
	return string(a)
}

func (b *beautifyUI) layoutFooter(gtx layout.Context) layout.Dimensions {
	b.mu.Lock()
	status, busy := b.status, b.busy
	b.mu.Unlock()
	return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				text, c := status, ui.TextMuted
				if b.errText != "" {
					text, c = b.errText, errorColor
				}
				if text == "" {
					return layout.Dimensions{}
				}
				l := material.Body2(b.th, text)
				l.Color = c
				return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, l.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				button := func(btn *widget.Clickable, label string, primary, needsIdle bool) layout.FlexChild {
					return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if busy && needsIdle {
							gtx = gtx.Disabled()
						}
						s := material.Button(b.th, btn, label)
						s.Inset = layout.Inset{Top: unit.Dp(8), Bottom: unit.Dp(8), Left: unit.Dp(12), Right: unit.Dp(12)}
						if !primary {
							s.Background = chipBg
						}
						return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, s.Layout)
					})
				}
				return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx,
					button(&b.cancelBtn, "Cancel", false, false),
					button(&b.copyBtn, "Copy", false, true),
					button(&b.saveBtn, "Save", false, true),
					button(&b.doneBtn, "Done", true, false),
				)
			}),
		)
	})
}
