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

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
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
	previewPadDp = 24
	swatchDp     = 30
)

var (
	windowBg = color.NRGBA{R: 0x14, G: 0x15, B: 0x18, A: 0xff}
	chipBg   = color.NRGBA{R: 0x2a, G: 0x2d, B: 0x33, A: 0xff}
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
	b := newBeautifyUI(ctx, img, initial, actions)
	ui.Invoke(b.build)
	b.win.Wait(ctx)
	b.tasks.Wait()
	if b.result == nil {
		return beautify.Style{}, nil, false, nil
	}
	return b.style, b.result, true, nil
}

// beautifyUI holds the style being edited. Only the GTK main thread
// touches it; Copy and Save render in goroutines from a copy of the style.
type beautifyUI struct {
	ctx     context.Context
	img     *image.RGBA
	actions Actions
	style   beautify.Style

	// The preview renders a downscaled copy with a proportionally scaled
	// style, and only when the style changes.
	small        *image.RGBA
	smallScale   float64
	preview      *image.RGBA
	previewStyle beautify.Style
	previewSurf  *cairo.Surface

	pickerOpen   bool
	customColor  editor.SimpleColor
	errText      string
	result       *image.RGBA
	tasks        sync.WaitGroup
	busy         bool
	status       string
	maxRadiusPix int

	// GTK widgets, nil until build.
	win      *ui.Window
	canvas   *gtk.DrawingArea
	swatches []*gtk.ToggleButton
	custom   *gtk.ToggleButton
	picker   *editor.ColorPicker
	sliders  struct {
		angle, padding, radius, shadow *slider
	}
	aspects []*gtk.ToggleButton
	statusL *gtk.Label
	actBtns []*gtk.Button
	syncing bool
}

func newBeautifyUI(ctx context.Context, img *image.RGBA, initial beautify.Style, actions Actions) *beautifyUI {
	b := &beautifyUI{
		ctx:          ctx,
		img:          img,
		actions:      actions,
		style:        initial,
		maxRadiusPix: min(maxRadiusUI, min(img.Rect.Dx(), img.Rect.Dy())/2),
	}
	b.small, b.smallScale = downscale(img, previewMax)
	if s, ok := initial.Background.(beautify.Solid); ok {
		b.customColor.C = s.Color
	} else {
		b.customColor.C = color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xff}
	}
	b.style.CornerRadius = min(b.style.CornerRadius, b.maxRadiusPix)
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

// --- Style changes ---------------------------------------------------------

func (b *beautifyUI) setPreset(i int) {
	b.style.Background = beautify.Presets[i].Background
	b.pickerOpen = false
}

// toggleCustom selects the custom colour and shows or hides its picker.
func (b *beautifyUI) toggleCustom() {
	b.pickerOpen = !b.pickerOpen
	b.style.Background = beautify.Solid{Color: b.customColor.C}
}

// customChanged applies a colour picked for the custom background, which
// is always opaque.
func (b *beautifyUI) customChanged() {
	b.customColor.C.A = 0xff
	b.style.Background = beautify.Solid{Color: b.customColor.C}
}

func (b *beautifyUI) setAngle(deg float64) {
	if g, ok := b.style.Background.(beautify.Gradient); ok {
		g.AngleDeg = math.Round(deg)
		b.style.Background = g
	}
}

func (b *beautifyUI) setShadow(blur int) {
	if blur == 0 {
		b.style.Shadow = beautify.Shadow{}
		return
	}
	b.style.Shadow = beautify.Shadow{Blur: blur, OffsetY: blur * 3 / 8, Opacity: beautify.DefaultShadow.Opacity}
}

// refreshPreview re-renders the preview when the style changed.
func (b *beautifyUI) refreshPreview() {
	if b.preview != nil && stylesEqual(b.previewStyle, b.style) {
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
	if b.previewSurf != nil {
		b.previewSurf.Close() // free the C buffer now, not at some GC
	}
	b.preview, b.previewStyle, b.previewSurf = out, b.style, nil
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

// run executes fn off the main thread and shows its outcome.
func (b *beautifyUI) run(fn func(beautify.Style) (string, error)) {
	if b.busy {
		return
	}
	b.busy, b.status = true, "Working…"
	b.sync()
	s := b.style
	b.tasks.Add(1)
	go func() {
		defer b.tasks.Done()
		msg, err := fn(s)
		if err != nil {
			slog.Error("beautify action failed", "err", err)
			msg = "Error: " + err.Error()
		}
		ui.Post(func() {
			b.busy, b.status = false, msg
			b.sync()
		})
	}()
}

// keyAction is what a key press does in the window.
type keyAction int

const (
	keyNone keyAction = iota
	keyEscape
	keyDone
	keyCopy
	keySave
)

func windowKey(k ui.Key) keyAction {
	switch {
	case k.Ctrl() && k.Val == gdk.KEY_c:
		return keyCopy
	case k.Ctrl() && k.Val == gdk.KEY_s:
		return keySave
	case !k.Plain():
		return keyNone
	case k.Val == gdk.KEY_Escape:
		return keyEscape
	case k.IsEnter():
		return keyDone
	default:
		return keyNone
	}
}

func (b *beautifyUI) handleKey(k ui.Key) bool {
	switch windowKey(k) {
	case keyEscape:
		if b.pickerOpen {
			b.pickerOpen = false
			b.sync()
			return true
		}
		b.win.Close()
	case keyDone:
		b.done()
	case keyCopy:
		b.run(b.copy)
	case keySave:
		b.run(b.save)
	case keyNone:
		return false
	}
	return true
}

func (b *beautifyUI) done() {
	if b.finish() {
		b.win.Close()
		return
	}
	b.sync()
}

// --- Drawing ---------------------------------------------------------------

// drawPreview fits the preview, centred, inside the area with a margin.
func (b *beautifyUI) drawPreview(cr *cairo.Context, size image.Point) {
	ui.FillRect(cr, image.Rectangle{Max: size}, windowBg)
	b.refreshPreview()
	if b.preview == nil {
		return
	}
	if b.previewSurf == nil {
		b.previewSurf = ui.Surface(b.preview)
	}
	ps := b.preview.Rect.Size()
	area := image.Rectangle{Max: size}.Inset(previewPadDp)
	scale := math.Min(1, math.Min(float64(area.Dx())/float64(ps.X), float64(area.Dy())/float64(ps.Y)))
	w, h := float64(ps.X)*scale, float64(ps.Y)*scale
	cr.Save()
	cr.Translate(float64(area.Min.X)+(float64(area.Dx())-w)/2, float64(area.Min.Y)+(float64(area.Dy())-h)/2)
	cr.Scale(scale, scale)
	cr.SetSource(ui.SurfacePattern(b.previewSurf, cairo.FilterGood))
	cr.Paint()
	cr.Restore()
}

// drawBackground fills r with a background as a swatch shows it.
func drawBackground(cr *cairo.Context, r image.Rectangle, bg beautify.Background) {
	switch bg := bg.(type) {
	case beautify.Gradient:
		grad, err := ui.LinearGradient(float64(r.Min.X), float64(r.Min.Y), float64(r.Max.X), float64(r.Max.Y), bg.From, bg.To)
		if err != nil {
			slog.Error("draw background swatch", "err", err)
			return
		}
		cr.SetSource(grad)
		cr.Rectangle(float64(r.Min.X), float64(r.Min.Y), float64(r.Dx()), float64(r.Dy()))
		cr.Fill()
	case beautify.Solid:
		ui.FillRect(cr, r, bg.Color)
	default:
		ui.FillRect(cr, r, chipBg)
	}
}

// --- GTK -------------------------------------------------------------------

// slider is a labelled gtk.Scale with its current value.
type slider struct {
	box   *gtk.Box
	scale *gtk.Scale
	value *gtk.Label
}

func newSlider(label string, maxVal float64, onChange func(float64)) *slider {
	s := &slider{
		scale: gtk.NewScaleWithRange(gtk.OrientationHorizontal, 0, math.Max(1, maxVal), 1),
		value: gtk.NewLabel(""),
	}
	s.scale.SetDrawValue(false)
	s.scale.SetHExpand(true)
	s.scale.ConnectValueChanged(func() { onChange(s.scale.Value()) })
	s.value.AddCSSClass("muted")
	name := gtk.NewLabel(label)
	name.SetXAlign(0)
	name.SetHExpand(true)
	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.Append(name)
	row.Append(s.value)
	s.box = gtk.NewBox(gtk.OrientationVertical, 0)
	s.box.SetMarginTop(4)
	s.box.SetMarginBottom(4)
	s.box.Append(row)
	s.box.Append(s.scale)
	return s
}

func (s *slider) set(v float64, text string) {
	s.scale.SetValue(v)
	s.value.SetText(text)
}

// build creates the window. It must run on the main thread.
func (b *beautifyUI) build() {
	b.win = ui.NewWindow(ui.WindowOptions{Title: WindowTitle, Width: 1100, Height: 680, MinWidth: 760, MinHeight: 480})

	b.canvas = gtk.NewDrawingArea()
	b.canvas.SetHExpand(true)
	b.canvas.SetVExpand(true)
	b.canvas.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) { b.drawPreview(cr, image.Pt(w, h)) })

	controls := gtk.NewBox(gtk.OrientationVertical, 0)
	controls.SetMarginStart(18)
	controls.SetMarginEnd(18)
	controls.Append(ui.Heading("Background"))
	controls.Append(b.buildSwatches())
	b.picker = editor.NewColorPicker(func() {
		b.customChanged()
		b.sync()
	})
	b.picker.Widget().SetMarginTop(8)
	controls.Append(b.picker.Widget())
	b.sliders.angle = newSlider("Gradient angle", 360, func(v float64) { b.change(func() { b.setAngle(v) }) })
	controls.Append(b.sliders.angle.box)
	controls.Append(ui.Heading("Layout"))
	b.sliders.padding = newSlider("Padding", maxPaddingUI, func(v float64) {
		b.change(func() { b.style.Padding = int(math.Round(v)) })
	})
	b.sliders.radius = newSlider("Corner radius", float64(b.maxRadiusPix), func(v float64) {
		b.change(func() { b.style.CornerRadius = min(int(math.Round(v)), b.maxRadiusPix) })
	})
	b.sliders.shadow = newSlider("Shadow", maxShadowUI, func(v float64) {
		b.change(func() { b.setShadow(int(math.Round(v))) })
	})
	for _, s := range []*slider{b.sliders.padding, b.sliders.radius, b.sliders.shadow} {
		controls.Append(s.box)
	}
	controls.Append(ui.Heading("Aspect ratio"))
	controls.Append(b.buildAspects())

	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetVExpand(true)
	scroll.SetChild(controls)

	panel := gtk.NewBox(gtk.OrientationVertical, 0)
	panel.SetSizeRequest(panelWidthDp, -1)
	panel.Append(scroll)
	panel.Append(b.buildFooter())

	root := gtk.NewBox(gtk.OrientationHorizontal, 0)
	root.Append(b.canvas)
	root.Append(panel)
	b.win.SetChild(root)
	ui.OnKey(&b.win.Widget, false, b.handleKey)
	b.sync()
	b.win.Present()
}

// change applies a control's change to the style, unless the change came
// from sync itself.
func (b *beautifyUI) change(apply func()) {
	if b.syncing {
		return
	}
	apply()
	b.sync()
}

// buildSwatches lays out the preset backgrounds and the custom colour,
// which a "+" marks.
func (b *beautifyUI) buildSwatches() gtk.Widgetter {
	flow := gtk.NewFlowBox()
	flow.SetSelectionMode(gtk.SelectionNone)
	flow.SetRowSpacing(8)
	flow.SetColumnSpacing(8)
	flow.SetMaxChildrenPerLine(8)
	for i, p := range beautify.Presets {
		btn := swatchButton(func(cr *cairo.Context, r image.Rectangle) { drawBackground(cr, r, p.Background) })
		btn.ConnectClicked(func() { b.change(func() { b.setPreset(i) }) })
		b.swatches = append(b.swatches, btn)
		flow.Insert(btn, -1)
	}
	b.custom = swatchButton(func(cr *cairo.Context, r image.Rectangle) {
		drawBackground(cr, r, beautify.Solid{Color: b.customColor.C})
		c := r.Min.Add(r.Size().Div(2))
		ui.FillRect(cr, image.Rect(c.X-5, c.Y-1, c.X+5, c.Y+1), ui.Text)
		ui.FillRect(cr, image.Rect(c.X-1, c.Y-5, c.X+1, c.Y+5), ui.Text)
	})
	b.custom.SetTooltipText("Custom colour")
	b.custom.ConnectClicked(func() { b.change(b.toggleCustom) })
	flow.Insert(b.custom, -1)
	return flow
}

func swatchButton(draw func(cr *cairo.Context, r image.Rectangle)) *gtk.ToggleButton {
	da := gtk.NewDrawingArea()
	da.SetContentWidth(swatchDp)
	da.SetContentHeight(swatchDp)
	da.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) {
		r := image.Rect(0, 0, w, h)
		ui.ClipRRect(cr, r, 6)
		draw(cr, r)
		cr.Restore()
	})
	btn := gtk.NewToggleButton()
	btn.SetChild(da)
	btn.SetCursor(ui.Cursor("pointer"))
	return btn
}

func (b *beautifyUI) buildAspects() gtk.Widgetter {
	row := gtk.NewBox(gtk.OrientationHorizontal, 8)
	for _, a := range beautify.Aspects {
		btn := gtk.NewToggleButtonWithLabel(aspectLabel(a))
		btn.AddCSSClass("chip")
		btn.ConnectClicked(func() { b.change(func() { b.style.Aspect = a }) })
		b.aspects = append(b.aspects, btn)
		row.Append(btn)
	}
	return row
}

func aspectLabel(a beautify.Aspect) string {
	if a == beautify.AspectAuto {
		return "Auto"
	}
	return string(a)
}

func (b *beautifyUI) buildFooter() gtk.Widgetter {
	b.statusL = gtk.NewLabel("")
	b.statusL.SetXAlign(0)
	b.statusL.SetWrap(true)

	cancel := gtk.NewButtonWithLabel("Cancel")
	cancel.ConnectClicked(b.win.Close)
	copyBtn := gtk.NewButtonWithLabel("Copy")
	copyBtn.ConnectClicked(func() { b.run(b.copy) })
	saveBtn := gtk.NewButtonWithLabel("Save")
	saveBtn.ConnectClicked(func() { b.run(b.save) })
	doneBtn := gtk.NewButtonWithLabel("Done")
	doneBtn.AddCSSClass("suggested-action")
	doneBtn.ConnectClicked(b.done)
	b.actBtns = []*gtk.Button{copyBtn, saveBtn}

	buttons := gtk.NewBox(gtk.OrientationHorizontal, 6)
	buttons.SetHAlign(gtk.AlignEnd)
	for _, btn := range []*gtk.Button{cancel, copyBtn, saveBtn, doneBtn} {
		buttons.Append(btn)
	}
	box := gtk.NewBox(gtk.OrientationVertical, 10)
	ui.SetMargins(&box.Widget, 16)
	box.Append(b.statusL)
	box.Append(buttons)
	return box
}

// sync shows the style on the controls and redraws the preview.
func (b *beautifyUI) sync() {
	if b.win == nil {
		return
	}
	b.syncing = true
	defer func() { b.syncing = false }()

	current := b.style.Background.String()
	for i, btn := range b.swatches {
		btn.SetActive(!b.pickerOpen && beautify.Presets[i].Background.String() == current)
	}
	b.custom.SetActive(b.pickerOpen)
	gtk.BaseWidget(b.custom.Child()).QueueDraw()
	b.picker.Widget().SetVisible(b.pickerOpen)
	if b.pickerOpen {
		b.picker.Bind(&b.customColor)
	}

	g, gradient := b.style.Background.(beautify.Gradient)
	b.sliders.angle.box.SetVisible(gradient)
	if gradient {
		b.sliders.angle.set(math.Mod(math.Mod(g.AngleDeg, 360)+360, 360), fmt.Sprintf("%.0f°", g.AngleDeg))
	}
	b.sliders.padding.set(float64(min(b.style.Padding, maxPaddingUI)), fmt.Sprintf("%d px", b.style.Padding))
	b.sliders.radius.set(float64(b.style.CornerRadius), fmt.Sprintf("%d px", b.style.CornerRadius))
	shadow := "off"
	if !b.style.Shadow.IsZero() {
		shadow = fmt.Sprintf("%d px", b.style.Shadow.Blur)
	}
	b.sliders.shadow.set(float64(min(b.style.Shadow.Blur, maxShadowUI)), shadow)
	for i, btn := range b.aspects {
		btn.SetActive(b.style.Aspect == beautify.Aspects[i])
	}

	b.refreshPreview()
	text := b.status
	b.statusL.RemoveCSSClass("error")
	b.statusL.AddCSSClass("muted")
	if b.errText != "" {
		text = b.errText
		b.statusL.RemoveCSSClass("muted")
		b.statusL.AddCSSClass("error")
	}
	b.statusL.SetText(text)
	b.statusL.SetVisible(text != "")
	for _, btn := range b.actBtns {
		btn.SetSensitive(!b.busy)
	}
	b.canvas.QueueDraw()
}
