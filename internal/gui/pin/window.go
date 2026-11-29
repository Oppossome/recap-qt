package pin

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"math"
	"path/filepath"
	"sync"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/gui/kit"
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

// pinUI is only touched on the main thread; background actions report
// back through ui.Post.
type pinUI struct {
	ctx  context.Context
	img  *image.RGBA
	opts Options
	controls

	win       *ui.Window
	qimg      *qt.QImage
	zoomBadge *qt.QLabel
	toast     *kit.Toast
	menu      *qt.QMenu
	opacity   int // opacity last applied to the window
	mapped    bool

	tasks sync.WaitGroup
	busy  bool
}

func newPinUI(ctx context.Context, img *image.RGBA, opts Options) *pinUI {
	p := &pinUI{ctx: ctx, img: img, opts: opts, controls: newControls(), opacity: 100, qimg: ui.QImage(img)}
	p.win = ui.NewWindow(ui.WindowOptions{
		// Until the window is shown the scale is unknown, so the title has
		// no position and the KWin script only styles the window.
		Title:       placement.PinTitle(placement.Pin{Slot: opts.Slot, Opacity: 100}),
		Undecorated: true,
	})
	p.win.SetWindowFlags(p.win.WindowFlags() | qt.WindowStaysOnTopHint)
	p.win.SetFocusPolicy(qt.StrongFocus)
	p.win.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		painter := ui.NewPainter(p.win.QWidget)
		defer painter.End()
		drawPin(painter, image.Pt(p.win.Width(), p.win.Height()), p.qimg, p.state)
	})

	p.zoomBadge = kit.Badge("")
	p.zoomBadge.SetParent(p.win.QWidget)
	p.zoomBadge.SetVisible(false)
	p.toast = kit.NewToast(p.win.QWidget, 4)

	p.connectInput()
	p.win.OnShown(p.onMap)
	p.sync()
	p.win.Show()
	return p
}

func (p *pinUI) connectInput() {
	ui.OnKey(p.win.QWidget, func(k ui.Key) bool {
		p.apply(p.key(k, p.menu != nil && p.menu.IsVisible()))
		return true
	})
	p.win.OnWheelEvent(func(_ func(*qt.QWheelEvent), ev *qt.QWheelEvent) {
		p.scroll(-float64(ev.AngleDelta().Y()), ev.Modifiers()&qt.ControlModifier != 0)
		p.sync()
	})
	var pressAt *qt.QPointF
	p.win.OnMousePressEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		switch ev.Button() {
		case qt.RightButton:
			p.openMenu(ev.GlobalPosition().ToPoint())
		case qt.LeftButton:
			pressAt = ev.Position()
		}
	})
	p.win.OnMouseMoveEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if pressAt == nil {
			return
		}
		pos := ev.Position()
		if math.Hypot(pos.X()-pressAt.X(), pos.Y()-pressAt.Y()) < dragThreshold {
			return
		}
		pressAt = nil
		// The compositor moves the window with the pointer.
		p.win.WindowHandle().StartSystemMove()
	})
	p.win.OnMouseReleaseEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) { pressAt = nil })
	p.win.OnMouseDoubleClickEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) { p.win.Close() })
}

// apply carries out the window side of an input action.
func (p *pinUI) apply(a action) {
	switch a {
	case actClose:
		p.win.Close()
		return
	case actCloseMenu:
		p.menu.Close()
	case actCopy:
		p.copy()
	case actSave:
		p.save()
	case actNone:
	}
	p.sync()
}

// scale is the window's device-pixel scale.
func (p *pinUI) scale() float64 { return p.win.DevicePixelRatioF() }

func (p *pinUI) onMap() {
	p.mapped = true
	h := ui.NativeHandle(p.win.QWidget)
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
	p.win.SetFocus()
}

// sync brings the window in line with the controls: size, title, opacity
// and the zoom badge.
func (p *pinUI) sync() {
	size := p.state.imageSize(p.img.Rect.Size())
	w, h := size.X+2*borderDp, size.Y+2*borderDp
	p.win.SetFixedSize2(w, h)
	p.win.SetWindowTitle(p.title(p.scale()))
	if p.state.opacity != p.opacity && p.mapped {
		p.opacity = p.state.opacity
		p.applyOpacity()
	}
	p.zoomBadge.SetText(fmt.Sprintf("%d%%", p.state.zoom))
	p.zoomBadge.AdjustSize()
	p.zoomBadge.Move(w-p.zoomBadge.Width()-4, 4)
	p.zoomBadge.SetVisible(p.state.zoom != 100)
	p.win.Update()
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
	err := placement.SetOpacity(ui.NativeHandle(p.win.QWidget), float64(p.state.opacity)/100)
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

// drawPin paints a pin of the given size: background, the image scaled to
// the model's zoom (nearest-neighbour when enlarged) and the border.
func drawPin(p *qt.QPainter, size image.Point, img *qt.QImage, state model) {
	ui.FillRect(p, image.Rectangle{Max: size}, ui.Colors().Bg)
	imgSize := state.imageSize(image.Pt(img.Width(), img.Height()))
	imgRect := image.Rectangle{Min: image.Pt(borderDp, borderDp)}
	imgRect.Max = imgRect.Min.Add(imgSize)
	if state.zoom <= 100 {
		p.SetRenderHint(qt.QPainter__SmoothPixmapTransform) // keep pixels crisp when enlarged
	}
	p.DrawImage6(ui.QRect(imgRect), img)
	ui.StrokeRect(p, imgRect.Inset(-borderDp), borderDp, ui.Colors().Border)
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
	do      func()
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
			label: fmt.Sprintf("Opacity %d%%", p.state.opacity), hint: "1–9", enabled: true,
			do: p.state.nextOpacity,
		})
	} else {
		entries = append(entries, menuEntry{label: "Opacity", hint: "unsupported"})
	}
	return append(entries,
		menuEntry{label: fmt.Sprintf("Reset Zoom (%d%%)", p.state.zoom), hint: "0", enabled: p.state.zoom != 100, do: p.state.resetZoom},
		menuEntry{label: "Close", hint: "Esc", enabled: true, do: func() { p.win.Close() }},
	)
}

// openMenu shows the context menu at at, in global coordinates. Its labels
// show the current state, so it is rebuilt each time.
func (p *pinUI) openMenu(at *qt.QPoint) {
	if p.menu != nil {
		p.menu.DeleteLater()
	}
	p.menu = qt.NewQMenu2()
	for _, e := range p.menuEntries() {
		// Qt shows the text after a tab as the shortcut column.
		act := p.menu.AddActionWithText(e.label + "\t" + e.hint)
		act.SetEnabled(e.enabled)
		if e.do != nil {
			do := e.do
			act.OnTriggered(func() {
				do()
				if p.win.IsVisible() {
					p.sync()
				}
			})
		}
	}
	p.menu.Popup(at)
}
