package pin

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
	borderDp = 1
	// dragThreshold is how far the pointer moves before a press becomes a
	// window move, so double-clicks still register.
	dragThreshold = 4
)

var (
	borderColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x2a}
	windowBg    = color.NRGBA{R: 0x18, G: 0x19, B: 0x1c, A: 0xff}
)

// Show opens the pin and blocks until it is closed or ctx is cancelled.
func Show(ctx context.Context, img *image.RGBA, opts Options) error {
	if img == nil || img.Rect.Empty() {
		return errors.New("pin: no image")
	}
	p := ui.Call(func() *pinUI { return newPinUI(ctx, img, opts) })
	p.win.Wait(ctx)
	p.tasks.Wait()
	return nil
}

// pinUI is only touched on the GTK main thread; background actions report
// back through ui.Post.
type pinUI struct {
	ctx  context.Context
	img  *image.RGBA
	opts Options
	controls

	win       *ui.Window
	canvas    *gtk.DrawingArea
	surface   *cairo.Surface
	zoomBadge *gtk.Label
	toast     *ui.Toast
	menu      *gtk.Popover
	opacity   int // opacity last applied to the window

	tasks sync.WaitGroup
	busy  bool
}

func newPinUI(ctx context.Context, img *image.RGBA, opts Options) *pinUI {
	p := &pinUI{ctx: ctx, img: img, opts: opts, controls: newControls(), opacity: 100}
	p.surface = ui.Surface(img)
	p.win = ui.NewWindow(ui.WindowOptions{
		// Until the window is mapped the scale is unknown, so the title has
		// no position and the KWin script only styles the window.
		Title:       placement.PinTitle(placement.Pin{Slot: opts.Slot, Opacity: 100}),
		Undecorated: true,
		Fixed:       true,
	})
	p.win.AddCSSClass("pin")

	p.canvas = gtk.NewDrawingArea()
	p.canvas.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) { p.draw(cr, w, h) })
	p.canvas.SetFocusable(true)

	p.zoomBadge = chip(gtk.AlignEnd, gtk.AlignStart)
	p.toast = ui.NewToast(p.win, false)
	placeChip(&p.toast.Widget, gtk.AlignStart, gtk.AlignEnd)

	overlay := gtk.NewOverlay()
	overlay.SetChild(p.canvas)
	overlay.AddOverlay(p.zoomBadge)
	overlay.AddOverlay(p.toast)
	p.win.SetChild(overlay)

	p.menu = gtk.NewPopover()
	p.menu.SetParent(p.canvas)
	p.menu.SetHasArrow(false)

	p.connectInput()
	p.win.ConnectMap(p.onMap)
	p.win.OnClose(func() { p.menu.Unparent() })
	p.sync()
	p.win.Present()
	return p
}

// chip is a small label on a dark rounded background over the image.
func chip(h, v gtk.Align) *gtk.Label {
	l := gtk.NewLabel("")
	l.AddCSSClass("chip")
	l.SetVisible(false)
	l.SetCanTarget(false)
	placeChip(&l.Widget, h, v)
	return l
}

// placeChip puts a chip in a corner of the pin, 4px from the edges.
func placeChip(w *gtk.Widget, h, v gtk.Align) {
	w.SetHAlign(h)
	w.SetVAlign(v)
	ui.SetMargins(w, 4)
}

func (p *pinUI) connectInput() {
	ui.OnKey(&p.win.Widget, false, func(k ui.Key) bool {
		p.apply(p.key(k, p.menu.Visible()))
		return true
	})

	scroll := gtk.NewEventControllerScroll(gtk.EventControllerScrollVertical | gtk.EventControllerScrollDiscrete)
	scroll.ConnectScroll(func(_, dy float64) bool {
		p.scroll(dy, scroll.CurrentEventState()&gdk.ControlMask != 0)
		p.sync()
		return true
	})
	p.canvas.AddController(scroll)

	click := gtk.NewGestureClick()
	click.SetButton(0) // all buttons
	click.ConnectPressed(func(n int, x, y float64) {
		switch click.CurrentButton() {
		case gdk.BUTTON_SECONDARY:
			p.openMenu(x, y)
		case gdk.BUTTON_PRIMARY:
			if n == 2 {
				p.win.Close()
			}
		}
	})
	p.canvas.AddController(click)

	drag := gtk.NewGestureDrag()
	drag.SetButton(gdk.BUTTON_PRIMARY)
	drag.ConnectDragUpdate(func(dx, dy float64) {
		if math.Hypot(dx, dy) < dragThreshold {
			return
		}
		x, y, _ := drag.StartPoint()
		device, at := drag.Device(), drag.CurrentEventTime()
		drag.Reset()
		p.beginMove(device, x, y, at)
	})
	p.canvas.AddController(drag)
}

// beginMove hands the window to the compositor to move with the pointer.
func (p *pinUI) beginMove(device gdk.Devicer, x, y float64, at uint32) {
	toplevel, ok := p.win.Surface().(gdk.Topleveller)
	if !ok {
		return
	}
	// Surface coordinates: the canvas fills the window, so widget
	// coordinates are the same.
	toplevel.BeginMove(device, gdk.BUTTON_PRIMARY, x, y, at)
}

// apply carries out the window side of an input action.
func (p *pinUI) apply(a action) {
	switch a {
	case actClose:
		p.win.Close()
	case actCloseMenu:
		p.menu.Popdown()
	case actCopy:
		p.copy()
	case actSave:
		p.save()
	case actNone:
	}
	p.sync()
}

// scale is the surface's device-pixel scale once it is mapped.
func (p *pinUI) scale() float64 {
	if s := p.win.Surface(); s != nil {
		return gdk.BaseSurface(s).Scale()
	}
	return 1
}

func (p *pinUI) onMap() {
	h := ui.NativeHandle(p.win.Window)
	p.opacityOK = placement.CanSetOpacity(h)
	scale := p.scale()
	border := max(1, int(borderDp*scale+0.5))
	position := placement.Center()
	if o := p.opts.Origin; o != nil {
		position = placement.At(o.Sub(image.Pt(border, border)))
	}
	err := placement.PlacePin(h, position)
	switch {
	case err == nil:
	case errors.Is(err, placement.ErrCompositorPlaced):
		slog.Debug("pin placed by compositor")
	default:
		slog.Warn("could not position pin", "err", err)
	}
	p.sync()
	p.canvas.GrabFocus()
}

// sync brings the window in line with the controls: size, title, opacity
// and the zoom badge.
func (p *pinUI) sync() {
	size := p.state.imageSize(p.img.Rect.Size())
	p.canvas.SetContentWidth(size.X + 2*borderDp)
	p.canvas.SetContentHeight(size.Y + 2*borderDp)
	p.win.SetTitle(p.title(p.scale()))
	if p.state.opacity != p.opacity && p.win.Mapped() {
		p.opacity = p.state.opacity
		p.applyOpacity()
	}
	p.zoomBadge.SetText(fmt.Sprintf("%d%%", p.state.zoom))
	p.zoomBadge.SetVisible(p.state.zoom != 100)
	p.canvas.QueueDraw()
}

// title encodes the pin's position (in compositor coordinates) and opacity
// for the KWin script.
func (p *pinUI) title(scale float64) string {
	pin := placement.Pin{Slot: p.opts.Slot, Opacity: p.state.opacity}
	if o := p.opts.Origin; o != nil {
		pin.HasOrigin = true
		// The border sits outside the image, which covers the original pixels.
		pin.Origin = image.Pt(int(float64(o.X)/scale)-borderDp, int(float64(o.Y)/scale)-borderDp)
	}
	return placement.PinTitle(pin)
}

func (p *pinUI) applyOpacity() {
	err := placement.SetOpacity(ui.NativeHandle(p.win.Window), float64(p.state.opacity)/100)
	switch {
	case err == nil, errors.Is(err, placement.ErrCompositorPlaced):
	case errors.Is(err, placement.ErrUnsupported):
		p.opacityOK = false
		p.state.setOpacity(100)
		p.opacity = 100
		p.toast.Show("Opacity is not supported on this desktop")
	default:
		slog.Warn("could not change pin opacity", "err", err)
		p.toast.Show("Error: " + err.Error())
	}
}

// draw paints the zoomed image inside a 1px border.
func (p *pinUI) draw(cr *cairo.Context, w, h int) {
	drawPin(cr, image.Pt(w, h), p.surface, p.state)
}

// drawPin paints a pin of the given size: background, the image scaled to
// the model's zoom (nearest-neighbour when enlarged) and the border.
func drawPin(cr *cairo.Context, size image.Point, img *cairo.Surface, state model) {
	ui.FillRect(cr, image.Rectangle{Max: size}, windowBg)
	imgSize := state.imageSize(image.Pt(img.Width(), img.Height()))
	imgRect := image.Rectangle{Min: image.Pt(borderDp, borderDp)}
	imgRect.Max = imgRect.Min.Add(imgSize)
	filter := cairo.FilterGood
	if state.zoom > 100 {
		filter = cairo.FilterNearest // keep pixels crisp when enlarged
	}
	ui.PaintSurfaceIn(cr, img, imgRect, 0, filter)
	ui.StrokeRect(cr, imgRect.Inset(-borderDp), borderDp, borderColor)
}

// run executes an action off the main thread and shows its outcome.
func (p *pinUI) run(fn func() (string, error)) {
	if p.busy {
		return
	}
	p.busy = true
	p.tasks.Add(1)
	go func() {
		defer p.tasks.Done()
		msg, err := fn()
		if err != nil {
			slog.Error("pin action failed", "err", err)
			msg = "Error: " + err.Error()
		}
		ui.Post(func() {
			p.busy = false
			p.toast.Show(msg)
		})
	}()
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
	label   string
	hint    string
	enabled bool
	// keepOpen leaves the menu open after the click.
	keepOpen bool
	do       func()
}

func (p *pinUI) menuEntries() []menuEntry {
	entries := []menuEntry{
		{label: "Copy", hint: "Ctrl+C", enabled: !p.busy, do: p.copy},
		{label: "Save", hint: "Ctrl+S", enabled: !p.busy, do: p.save},
	}
	if p.opts.Actions.CopyText != nil {
		entries = append(entries, menuEntry{label: "Copy Text", enabled: !p.busy, do: p.copyText})
	}
	if p.opacityOK {
		entries = append(entries, menuEntry{
			label: fmt.Sprintf("Opacity %d%%", p.state.opacity), hint: "1–9", enabled: true, keepOpen: true,
			do: p.state.nextOpacity,
		})
	} else {
		entries = append(entries, menuEntry{label: "Opacity", hint: "unsupported"})
	}
	return append(entries,
		menuEntry{label: fmt.Sprintf("Reset Zoom (%d%%)", p.state.zoom), hint: "0", enabled: p.state.zoom != 100, do: p.state.resetZoom},
		menuEntry{label: "Close", hint: "Esc", enabled: true, do: p.win.Close},
	)
}

// openMenu shows the context menu at (x, y) in canvas coordinates.
func (p *pinUI) openMenu(x, y float64) {
	p.fillMenu()
	rect := gdk.NewRectangle(int(x), int(y), 1, 1)
	p.menu.SetPointingTo(&rect)
	p.menu.Popup()
}

// fillMenu rebuilds the menu, whose labels show the current state.
func (p *pinUI) fillMenu() {
	box := gtk.NewBox(gtk.OrientationVertical, 0)
	box.SetSizeRequest(170, -1)
	for _, e := range p.menuEntries() {
		box.Append(p.menuRow(e))
	}
	p.menu.SetChild(box)
}

func (p *pinUI) menuRow(e menuEntry) gtk.Widgetter {
	btn := ui.NewMenuRow(nil, e.label, e.hint, e.enabled)
	btn.ConnectClicked(func() {
		if !e.keepOpen {
			p.menu.Popdown()
		}
		e.do()
		p.sync()
		if e.keepOpen {
			p.fillMenu()
		}
	})
	return btn
}
