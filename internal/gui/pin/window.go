package pin

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"path/filepath"
	"sync"
	"time"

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

	"github.com/Oppossome/goshot/internal/gui/ui"
	"github.com/Oppossome/goshot/internal/platform/placement"
)

// Actions performs the pin's menu operations; injected so this package
// does not depend on clipboard, output or OCR details.
type Actions struct {
	Copy func(ctx context.Context, img image.Image) error
	// Save writes the image and returns the path it was written to.
	Save func(img image.Image) (string, error)
	// CopyText recognises and copies the image's text and returns a short
	// status message; nil hides Copy Text.
	CopyText func(ctx context.Context, img image.Image) (string, error)
}

// Options configures a pin.
type Options struct {
	// Slot numbers pins so their window titles are unique.
	Slot int
	// Origin is where the image was captured, in global screen pixels; the
	// pin opens there, over the original pixels. Nil centres the pin.
	Origin  *image.Point
	Actions Actions
}

const (
	borderDp        = 1
	menuItemDp      = 26
	menuWidthDp     = 170
	doubleClickTime = 400 * time.Millisecond
	toastDuration   = 2500 * time.Millisecond
)

var (
	borderColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x2a}
	menuBorder  = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x2a}
	menuHover   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x18}
	toastBg     = color.NRGBA{A: 0xc0}
	windowBg    = color.NRGBA{R: 0x18, G: 0x19, B: 0x1c, A: 0xff}
)

// Show opens the pin and blocks until it is closed or ctx is cancelled.
func Show(ctx context.Context, img *image.RGBA, opts Options) error {
	if img == nil || img.Rect.Empty() {
		return errors.New("pin: no image")
	}
	w := new(app.Window)
	p := newPinUI(ctx, img, opts, w.Invalidate)
	initial := p.windowSize(1)
	w.Option(
		// Until the first frame reveals the scale, the title has no
		// position, so the KWin script only styles the window.
		app.Title(placement.PinTitle(placement.Pin{Slot: opts.Slot, Opacity: 100})),
		app.Size(unit.Dp(initial.X), unit.Dp(initial.Y)),
		app.MinSize(unit.Dp(initial.X), unit.Dp(initial.Y)),
		app.MaxSize(unit.Dp(initial.X), unit.Dp(initial.Y)),
		app.Decorated(false),
		app.TopMost(true),
	)
	stop := context.AfterFunc(ctx, w.Invalidate)
	defer stop()

	var (
		ops     op.Ops
		view    app.ViewEvent
		placed  bool
		closing bool
		size    image.Point // last requested window size in px
		opacity = 100
		title   string
	)
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			p.wait()
			if e.Err != nil {
				return fmt.Errorf("pin window: %w", e.Err)
			}
			return nil
		case app.ViewEvent:
			view = e
		case app.FrameEvent:
			scale := e.Metric.PxPerDp
			if view != nil && view.Valid() && !placed {
				placed = true
				p.place(view, scale)
				p.opacityOK = placement.CanSetOpacity(view)
			}
			if want := p.windowSize(scale); want != size {
				size = want
				dp := image.Pt(int(float32(want.X)/scale+0.5), int(float32(want.Y)/scale+0.5))
				w.Option(app.Size(unit.Dp(dp.X), unit.Dp(dp.Y)), app.MinSize(unit.Dp(dp.X), unit.Dp(dp.Y)), app.MaxSize(unit.Dp(dp.X), unit.Dp(dp.Y)))
			}
			if t := p.title(scale); t != title {
				title = t
				w.Option(app.Title(t))
			}
			if view != nil && view.Valid() && p.state.opacity != opacity {
				opacity = p.state.opacity
				p.applyOpacity(view)
			}
			gtx := app.NewContext(&ops, e)
			done := p.layout(gtx, view)
			e.Frame(gtx.Ops)
			if (done || ctx.Err() != nil) && !closing {
				closing = true
				w.Perform(system.ActionClose)
			}
		}
	}
}

type pinUI struct {
	ctx     context.Context
	img     *image.RGBA
	imgOp   paint.ImageOp
	opts    Options
	th      *material.Theme
	state   model
	focused bool

	// opacityOK is false once the desktop reported it cannot change
	// window opacity; the opacity controls are then disabled.
	opacityOK bool

	menuOpen bool
	menuAt   image.Point
	menu     struct {
		copy, save, text, opacity, reset, close widget.Clickable
	}

	pressPos  f32.Point
	pressed   bool
	lastClick time.Time

	invalidate  func()
	tasks       sync.WaitGroup
	mu          sync.Mutex
	busy        bool
	status      string
	statusUntil time.Time
}

func newPinUI(ctx context.Context, img *image.RGBA, opts Options, invalidate func()) *pinUI {
	return &pinUI{
		ctx:        ctx,
		img:        img,
		imgOp:      paint.NewImageOp(img),
		opts:       opts,
		th:         ui.NewTheme(),
		state:      newModel(),
		opacityOK:  true,
		invalidate: invalidate,
	}
}

func (p *pinUI) wait() { p.tasks.Wait() }

// windowSize is the window size in pixels: the zoomed image plus its
// border, grown while the menu is open so the menu fits.
func (p *pinUI) windowSize(scale float32) image.Point {
	border := max(1, int(borderDp*scale+0.5))
	size := p.state.imageSize(p.img.Rect.Size()).Add(image.Pt(2*border, 2*border))
	if p.menuOpen {
		m := p.menuSize(scale)
		size.X = max(size.X, m.X+2*border)
		size.Y = max(size.Y, m.Y+2*border)
	}
	return size
}

func (p *pinUI) menuSize(scale float32) image.Point {
	dp := func(v int) int { return int(float32(v)*scale + 0.5) }
	return image.Pt(dp(menuWidthDp), len(p.menuEntries())*dp(menuItemDp)+2*dp(4))
}

// title encodes the pin's position (in compositor coordinates) and opacity
// for the KWin script.
func (p *pinUI) title(scale float32) string {
	pin := placement.Pin{Slot: p.opts.Slot, Opacity: p.state.opacity}
	if o := p.opts.Origin; o != nil {
		pin.HasOrigin = true
		// The border sits outside the image, which covers the original pixels.
		pin.Origin = image.Pt(int(float32(o.X)/scale)-borderDp, int(float32(o.Y)/scale)-borderDp)
	}
	return placement.PinTitle(pin)
}

func (p *pinUI) place(view app.ViewEvent, scale float32) {
	border := max(1, int(borderDp*scale+0.5))
	position := placement.Center()
	if o := p.opts.Origin; o != nil {
		position = placement.At(o.Sub(image.Pt(border, border)))
	}
	err := placement.PlacePin(view, position)
	switch {
	case err == nil:
	case errors.Is(err, placement.ErrCompositorPlaced):
		slog.Debug("pin placed by compositor")
	default:
		slog.Warn("could not position pin", "err", err)
	}
}

func (p *pinUI) applyOpacity(view app.ViewEvent) {
	err := placement.SetOpacity(view, float64(p.state.opacity)/100)
	switch {
	case err == nil, errors.Is(err, placement.ErrCompositorPlaced):
	case errors.Is(err, placement.ErrUnsupported):
		p.opacityOK = false
		p.state.setOpacity(100)
		p.toast("Opacity is not supported on this desktop")
	default:
		slog.Warn("could not change pin opacity", "err", err)
		p.toast("Error: " + err.Error())
	}
}

// layout draws the pin and reports whether it should close.
func (p *pinUI) layout(gtx layout.Context, view app.ViewEvent) bool {
	full := image.Rectangle{Max: gtx.Constraints.Max}
	if p.updateMenu(gtx) {
		return true
	}
	if p.handleInput(gtx, full, view) {
		return true
	}

	paint.FillShape(gtx.Ops, windowBg, clip.Rect(full).Op())
	border := max(1, gtx.Dp(borderDp))
	imgRect := image.Rectangle{Min: image.Pt(border, border)}
	imgRect.Max = imgRect.Min.Add(p.state.imageSize(p.img.Rect.Size()))
	scale := float32(imgRect.Dx()) / float32(p.img.Rect.Dx())
	cl := clip.Rect(imgRect).Push(gtx.Ops)
	aff := f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(f32.Pt(float32(border), float32(border)))
	st := op.Affine(aff).Push(gtx.Ops)
	p.imgOp.Filter = paint.FilterLinear
	if p.state.zoom > 100 {
		p.imgOp.Filter = paint.FilterNearest // keep pixels crisp when enlarged
	}
	p.imgOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	cl.Pop()
	ui.StrokeRect(gtx.Ops, imgRect.Inset(-border), border, borderColor)

	p.layoutZoomBadge(gtx, imgRect)
	p.layoutToast(gtx, full)
	p.layoutMenu(gtx, full)
	return false
}

func (p *pinUI) handleInput(gtx layout.Context, full image.Rectangle, view app.ViewEvent) bool {
	area := clip.Rect(full).Push(gtx.Ops)
	if !p.menuOpen {
		// Dragging moves the window (Wayland and Windows; X11 uses MoveBy).
		system.ActionInputOp(system.ActionMove).Add(gtx.Ops)
	}
	event.Op(gtx.Ops, p)
	area.Pop()
	if !p.focused {
		gtx.Execute(key.FocusCmd{Tag: p})
		p.focused = true
	}
	for {
		ev, ok := gtx.Event(
			pointer.Filter{
				Target:  p,
				Kinds:   pointer.Press | pointer.Drag | pointer.Release | pointer.Scroll,
				ScrollY: pointer.ScrollRange{Min: -1 << 20, Max: 1 << 20},
			},
			key.FocusFilter{Target: p},
			key.Filter{Focus: p, Name: key.NameEscape},
			key.Filter{Focus: p, Name: "+", Optional: key.ModShift},
			key.Filter{Focus: p, Name: "=", Optional: key.ModShift},
			key.Filter{Focus: p, Name: "-"},
			key.Filter{Focus: p, Name: "C", Required: key.ModShortcut},
			key.Filter{Focus: p, Name: "S", Required: key.ModShortcut},
			key.Filter{Focus: p, Name: "0"}, key.Filter{Focus: p, Name: "1"}, key.Filter{Focus: p, Name: "2"},
			key.Filter{Focus: p, Name: "3"}, key.Filter{Focus: p, Name: "4"}, key.Filter{Focus: p, Name: "5"},
			key.Filter{Focus: p, Name: "6"}, key.Filter{Focus: p, Name: "7"}, key.Filter{Focus: p, Name: "8"},
			key.Filter{Focus: p, Name: "9"},
		)
		if !ok {
			return false
		}
		switch e := ev.(type) {
		case pointer.Event:
			if p.handlePointer(gtx, e, view) {
				return true
			}
		case key.Event:
			if e.State == key.Press && p.handleKey(e) {
				return true
			}
		}
	}
}

func (p *pinUI) handlePointer(gtx layout.Context, e pointer.Event, view app.ViewEvent) bool {
	switch e.Kind {
	case pointer.Scroll:
		steps := 1
		if e.Scroll.Y > 0 {
			steps = -1 // scrolling down shrinks / fades
		}
		if e.Modifiers.Contain(key.ModCtrl) {
			if p.opacityOK {
				p.state.opacityBy(steps)
			}
		} else {
			p.state.zoomBy(steps)
		}
	case pointer.Press:
		if e.Buttons.Contain(pointer.ButtonSecondary) {
			p.menuOpen = true
			p.menuAt = e.Position.Round()
			return false
		}
		if !e.Buttons.Contain(pointer.ButtonPrimary) {
			return false
		}
		if p.menuOpen {
			p.menuOpen = false // a click outside the menu closes it
			return false
		}
		if gtx.Now.Sub(p.lastClick) < doubleClickTime {
			return true
		}
		p.lastClick = gtx.Now
		p.pressPos, p.pressed = e.Position, true
	case pointer.Drag:
		if !p.pressed {
			return false
		}
		d := e.Position.Sub(p.pressPos).Round()
		if d == (image.Point{}) || view == nil {
			return false
		}
		if err := placement.MoveBy(view, d); err != nil && !errors.Is(err, placement.ErrCompositorPlaced) {
			slog.Debug("move pin", "err", err)
		}
	case pointer.Release:
		p.pressed = false
	}
	return false
}

// handleKey applies a key press and reports whether the pin should close.
func (p *pinUI) handleKey(e key.Event) bool {
	switch e.Name {
	case key.NameEscape:
		if p.menuOpen {
			p.menuOpen = false
			return false
		}
		return true
	case "+", "=":
		p.state.zoomBy(1)
	case "-":
		p.state.zoomBy(-1)
	case "0":
		p.state.resetZoom()
		p.state.setOpacity(100)
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		if p.opacityOK {
			p.state.setOpacity(int(e.Name[0]-'0') * 10)
		}
	case "C":
		p.copy()
	case "S":
		p.save()
	}
	return false
}

// run executes an action off the UI goroutine and shows its outcome.
func (p *pinUI) run(fn func() (string, error)) {
	p.mu.Lock()
	if p.busy {
		p.mu.Unlock()
		return
	}
	p.busy = true
	p.mu.Unlock()
	p.tasks.Add(1)
	go func() {
		defer p.tasks.Done()
		msg, err := fn()
		if err != nil {
			slog.Error("pin action failed", "err", err)
			msg = "Error: " + err.Error()
		}
		p.mu.Lock()
		p.busy = false
		p.mu.Unlock()
		p.toast(msg)
	}()
}

func (p *pinUI) toast(msg string) {
	p.mu.Lock()
	p.status, p.statusUntil = msg, time.Now().Add(toastDuration)
	p.mu.Unlock()
	p.invalidate()
}

func (p *pinUI) copy() {
	p.run(func() (string, error) {
		if err := p.opts.Actions.Copy(p.ctx, p.img); err != nil {
			return "", err
		}
		return "Copied", nil
	})
}

func (p *pinUI) save() {
	p.run(func() (string, error) {
		path, err := p.opts.Actions.Save(p.img)
		if err != nil {
			return "", err
		}
		return "Saved " + filepath.Base(path), nil
	})
}

func (p *pinUI) copyText() {
	if p.opts.Actions.CopyText == nil {
		return
	}
	p.run(func() (string, error) { return p.opts.Actions.CopyText(p.ctx, p.img) })
}

type menuEntry struct {
	btn     *widget.Clickable
	label   string
	hint    string
	enabled bool
}

func (p *pinUI) menuEntries() []menuEntry {
	p.mu.Lock()
	busy := p.busy
	p.mu.Unlock()
	entries := []menuEntry{
		{&p.menu.copy, "Copy", "Ctrl+C", !busy},
		{&p.menu.save, "Save", "Ctrl+S", !busy},
	}
	if p.opts.Actions.CopyText != nil {
		entries = append(entries, menuEntry{&p.menu.text, "Copy Text", "", !busy})
	}
	if p.opacityOK {
		entries = append(entries, menuEntry{&p.menu.opacity, fmt.Sprintf("Opacity %d%%", p.state.opacity), "1–9", true})
	} else {
		entries = append(entries, menuEntry{&p.menu.opacity, "Opacity", "unsupported", false})
	}
	return append(entries,
		menuEntry{&p.menu.reset, fmt.Sprintf("Reset Zoom (%d%%)", p.state.zoom), "0", p.state.zoom != 100},
		menuEntry{&p.menu.close, "Close", "Esc", true},
	)
}

// updateMenu handles menu clicks and reports whether the pin should close.
func (p *pinUI) updateMenu(gtx layout.Context) bool {
	clicked := func(b *widget.Clickable) bool {
		if b.Clicked(gtx) {
			p.menuOpen = false
			return true
		}
		return false
	}
	switch {
	case clicked(&p.menu.copy):
		p.copy()
	case clicked(&p.menu.save):
		p.save()
	case clicked(&p.menu.text):
		p.copyText()
	case clicked(&p.menu.opacity):
		p.menuOpen = true // stay open while cycling
		p.state.nextOpacity()
	case clicked(&p.menu.reset):
		p.state.resetZoom()
	case clicked(&p.menu.close):
		return true
	}
	return false
}

func (p *pinUI) layoutMenu(gtx layout.Context, full image.Rectangle) {
	if !p.menuOpen {
		return
	}
	entries := p.menuEntries()
	itemH, pad := gtx.Dp(menuItemDp), gtx.Dp(4)
	size := image.Pt(gtx.Dp(menuWidthDp), len(entries)*itemH+2*pad)
	// Open at the click, kept inside the window (which grows to fit).
	at := image.Pt(min(p.menuAt.X, full.Max.X-size.X), min(p.menuAt.Y, full.Max.Y-size.Y))
	at = image.Pt(max(0, at.X), max(0, at.Y))
	menu := image.Rectangle{Min: at, Max: at.Add(size)}
	radius := gtx.Dp(6)
	ui.FillRRect(gtx.Ops, menu, radius, ui.Panel)
	paint.FillShape(gtx.Ops, menuBorder, clip.Stroke{Path: clip.UniformRRect(menu, radius).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}.Op())
	for i, it := range entries {
		r := image.Rect(menu.Min.X+pad, menu.Min.Y+pad+i*itemH, menu.Max.X-pad, menu.Min.Y+pad+(i+1)*itemH)
		p.menuItem(gtx, it, r)
	}
}

func (p *pinUI) menuItem(gtx layout.Context, it menuEntry, r image.Rectangle) {
	st := op.Offset(r.Min).Push(gtx.Ops)
	defer st.Pop()
	gtx.Constraints = layout.Exact(r.Size())
	if !it.enabled {
		gtx = gtx.Disabled()
	}
	it.btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := r.Size()
		if it.enabled && it.btn.Hovered() {
			ui.FillRRect(gtx.Ops, image.Rectangle{Max: size}, gtx.Dp(4), menuHover)
		}
		fg := ui.Text
		if !it.enabled {
			fg = ui.TextMuted
		}
		inset := gtx.Dp(10)
		p.label(gtx, it.label, unit.Sp(13), fg, size, func(int) int { return inset })
		p.label(gtx, it.hint, unit.Sp(11), ui.TextMuted, size, func(w int) int { return size.X - inset - w })
		return layout.Dimensions{Size: size}
	})
}

// label draws text vertically centred in a row; x receives the text width
// and returns its left edge.
func (p *pinUI) label(gtx layout.Context, text string, size unit.Sp, c color.NRGBA, row image.Point, x func(w int) int) {
	if text == "" {
		return
	}
	macro := op.Record(gtx.Ops)
	l := material.Label(p.th, size, text)
	l.Color = c
	l.MaxLines = 1
	lgtx := gtx
	lgtx.Constraints = layout.Constraints{Max: row}
	dims := l.Layout(lgtx)
	call := macro.Stop()
	st := op.Offset(image.Pt(x(dims.Size.X), (row.Y-dims.Size.Y)/2)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
}

// layoutZoomBadge shows the zoom level when it is not 100%.
func (p *pinUI) layoutZoomBadge(gtx layout.Context, img image.Rectangle) {
	if p.state.zoom == 100 {
		return
	}
	p.chip(gtx, fmt.Sprintf("%d%%", p.state.zoom), func(size image.Point) image.Point {
		return image.Pt(img.Max.X-size.X-gtx.Dp(4), img.Min.Y+gtx.Dp(4))
	})
}

func (p *pinUI) layoutToast(gtx layout.Context, full image.Rectangle) {
	p.mu.Lock()
	status, until := p.status, p.statusUntil
	p.mu.Unlock()
	if status == "" || !gtx.Now.Before(until) {
		return
	}
	gtx.Execute(op.InvalidateCmd{At: until})
	p.chip(gtx, status, func(size image.Point) image.Point {
		return image.Pt(full.Min.X+gtx.Dp(4), full.Max.Y-size.Y-gtx.Dp(4))
	})
}

// chip draws a small label on a dark rounded background; place receives
// the chip size and returns its top-left corner.
func (p *pinUI) chip(gtx layout.Context, text string, place func(size image.Point) image.Point) {
	pad := image.Pt(gtx.Dp(6), gtx.Dp(3))
	macro := op.Record(gtx.Ops)
	l := material.Label(p.th, unit.Sp(11), text)
	l.Color = ui.Text
	l.MaxLines = 1
	lgtx := gtx
	lgtx.Constraints = layout.Constraints{Max: gtx.Constraints.Max}
	dims := l.Layout(lgtx)
	call := macro.Stop()
	size := dims.Size.Add(pad.Mul(2))
	pos := place(size)
	ui.FillRRect(gtx.Ops, image.Rectangle{Min: pos, Max: pos.Add(size)}, gtx.Dp(4), toastBg)
	st := op.Offset(pos.Add(pad)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
}
