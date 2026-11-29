package quickaccess

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"path/filepath"
	"strings"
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
	"golang.org/x/exp/shiny/materialdesign/icons"
	xdraw "golang.org/x/image/draw"

	"github.com/Oppossome/goshot/internal/gui/ui"
	"github.com/Oppossome/goshot/internal/platform/placement"
)

// Item is a finished capture.
type Item struct {
	// Image is the capture, or a recording's thumbnail when Video is set.
	Image *image.RGBA
	// SavedPath is the file the capture was already written to, if any.
	SavedPath string
	// Video is set for recordings: Copy and Save then act on the file.
	Video *Video
}

// Video describes a recording shown in the popup.
type Video struct {
	Path     string
	Duration time.Duration
}

// Actions performs the popup's operations; injected so this package does not
// depend on clipboard/output details.
type Actions struct {
	Copy func(ctx context.Context, img image.Image) error
	// Save writes the image and returns the path it was written to.
	Save func(img image.Image) (string, error)
	// CopyFile and SaveFile handle recordings (Video items).
	CopyFile func(ctx context.Context, path string) error
	SaveFile func(path string) (string, error)
	// CanTrim offers Trim… for recordings; Show then returns Trim.
	CanTrim bool
	// CanOCR offers Copy Text for images; Show then returns OCR. It is
	// false when tesseract is missing.
	CanOCR bool
}

// Options configures the popup.
type Options struct {
	// Slot stacks multiple popups; 0 is the bottom-most.
	Slot int
	// Timeout is how long the popup stays without interaction.
	Timeout time.Duration
}

const (
	popupWidthDp     = 300
	popupMinHeightDp = 110
	popupMaxHeightDp = 300
	thumbPixelsMax   = 900 // pre-scaled thumbnail width cap (covers 3x HiDPI)
	menuItemDp       = 26
	menuButtonDp     = 26
	framePadDp       = 5 // dark mat around the image
	imageRadiusDp    = 6
	toastDuration    = 2500 * time.Millisecond
)

var (
	borderColor    = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x2a}
	imageEdgeColor = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x22}
	chipColor      = color.NRGBA{A: 0xa0}
	chipHover      = color.NRGBA{A: 0xd0}
	menuHover      = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x18}
	menuIcon       = mustIcon(icons.NavigationMenu)
	closeIcon      = mustIcon(icons.NavigationClose)
	popupBgColor   = color.NRGBA{R: 0x18, G: 0x19, B: 0x1c, A: 0xff}
)

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(fmt.Sprintf("load icon: %v", err))
	}
	return ic
}

// popupHeightDp sizes the popup so the image, inside its mat, keeps its
// aspect ratio at a fixed
// width, clamped so very wide or tall captures stay usable.
func popupHeightDp(imgW, imgH, menuItems int) int {
	minH := max(popupMinHeightDp, menuBottomDp(menuItems)+framePadDp)
	if imgW <= 0 || imgH <= 0 {
		return minH
	}
	inner := float64(popupWidthDp - 2*framePadDp)
	h := int(inner*float64(imgH)/float64(imgW)+0.5) + 2*framePadDp
	return max(minH, min(h, popupMaxHeightDp))
}

// menuTopDp is where the dropdown menu starts, below the menu button.
const menuTopDp = framePadDp + 6 + menuButtonDp + 4

// menuBottomDp is where a menu of n items ends (rows plus padding).
func menuBottomDp(n int) int { return menuTopDp + n*menuItemDp + 2*4 }

// Outcome is how the popup closed.
type Outcome int

// Popup outcomes.
const (
	// Dismissed means closed or timed out.
	Dismissed Outcome = iota
	// Trim means the user chose Trim… on a recording.
	Trim
	// OCR means the user chose Copy Text on an image.
	OCR
	// Pin means the user chose Pin on an image.
	Pin
	// Beautify means the user chose Beautify… on an image.
	Beautify
)

// Show displays the popup and blocks until it is dismissed or the user picks
// an action that needs another window (Trim, OCR, Pin, Beautify).
func Show(ctx context.Context, item Item, opts Options, actions Actions) (Outcome, error) {
	if item.Image == nil || item.Image.Rect.Empty() {
		return Dismissed, errors.New("quickaccess: no image")
	}
	height := unit.Dp(popupHeightDp(item.Image.Rect.Dx(), item.Image.Rect.Dy(), menuItemCount(item, actions)))
	w := new(app.Window)
	w.Option(
		app.Title(placement.PopupTitle(opts.Slot)),
		app.Size(popupWidthDp, height),
		app.MinSize(popupWidthDp, height),
		app.MaxSize(popupWidthDp, height),
		app.Decorated(false),
		app.TopMost(true),
	)
	stop := context.AfterFunc(ctx, w.Invalidate)
	defer stop()

	p := newPopup(ctx, item, opts, actions, w.Invalidate)
	var (
		ops     op.Ops
		view    app.ViewEvent
		placed  bool
		closing bool
	)
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			p.wait()
			if e.Err != nil {
				return Dismissed, fmt.Errorf("quick access window: %w", e.Err)
			}
			return p.outcome, nil
		case app.ViewEvent:
			view = e
		case app.FrameEvent:
			if view != nil && view.Valid() && !placed {
				placed = true
				place(view, opts.Slot, e.Metric.PxPerDp)
			}
			gtx := app.NewContext(&ops, e)
			done := p.layout(gtx)
			e.Frame(gtx.Ops)
			if (done || ctx.Err() != nil) && !closing {
				closing = true
				w.Perform(system.ActionClose)
			}
		}
	}
}

func place(view app.ViewEvent, slot int, scale float32) {
	err := placement.PlacePopup(view, slot, scale)
	switch {
	case err == nil:
	case errors.Is(err, placement.ErrCompositorPlaced):
		slog.Debug("quick access popup placed by compositor")
	default:
		slog.Warn("could not position quick access popup", "err", err)
	}
}

type popup struct {
	ctx     context.Context
	item    Item
	actions Actions
	th      *material.Theme
	thumb   paint.ImageOp
	tsize   image.Point
	timer   *dismissTimer
	focused bool
	hovered bool

	menuOpen                     bool
	menuBtn, closeBtn            widget.Clickable
	copyItem, saveItem, trimItem widget.Clickable
	ocrItem, pinItem, beautyItem widget.Clickable
	outcome                      Outcome // why the popup is closing
	invalidate                   func()
	tasks                        sync.WaitGroup
	mu                           sync.Mutex
	status                       string
	statusUntil                  time.Time
	savedPath                    string
	busy                         bool
}

func newPopup(ctx context.Context, item Item, opts Options, actions Actions, invalidate func()) *popup {
	thumb := thumbnail(item.Image)
	return &popup{
		ctx:        ctx,
		item:       item,
		actions:    actions,
		th:         ui.NewTheme(),
		thumb:      paint.NewImageOp(thumb),
		tsize:      thumb.Rect.Size(),
		timer:      newDismissTimer(time.Now(), opts.Timeout),
		invalidate: invalidate,
		savedPath:  item.SavedPath,
	}
}

// wait blocks until running actions (e.g. a clipboard write) finish.
func (p *popup) wait() { p.tasks.Wait() }

// fitSize scales (w,h) to fit within (bw,bh) keeping aspect, never upscaling.
func fitSize(w, h, bw, bh int) (int, int) {
	scale := min(1, min(float64(bw)/float64(w), float64(bh)/float64(h)))
	return max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
}

func thumbnail(src *image.RGBA) *image.RGBA {
	b := src.Bounds()
	w, h := fitSize(b.Dx(), b.Dy(), thumbPixelsMax, thumbPixelsMax*popupMaxHeightDp/popupWidthDp)
	if w == b.Dx() && h == b.Dy() {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Rect, src, b, xdraw.Src, nil)
	return dst
}

// run executes an action off the UI goroutine and shows its outcome as a
// short-lived toast.
func (p *popup) run(fn func() (string, error)) {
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
			slog.Error("quick access action failed", "err", err)
			msg = "Error: " + err.Error()
		}
		p.mu.Lock()
		p.busy, p.status, p.statusUntil = false, msg, time.Now().Add(toastDuration)
		p.mu.Unlock()
		p.invalidate()
	}()
}

func (p *popup) copy() {
	p.run(func() (string, error) {
		var err error
		if p.item.Video != nil {
			err = p.actions.CopyFile(p.ctx, p.item.Video.Path)
		} else {
			err = p.actions.Copy(p.ctx, p.item.Image)
		}
		if err != nil {
			return "", err
		}
		return "Copied to clipboard", nil
	})
}

func (p *popup) save() {
	p.mu.Lock()
	saved := p.savedPath != ""
	p.mu.Unlock()
	if saved {
		return
	}
	p.run(func() (string, error) {
		var (
			path string
			err  error
		)
		if p.item.Video != nil {
			path, err = p.actions.SaveFile(p.item.Video.Path)
		} else {
			path, err = p.actions.Save(p.item.Image)
		}
		if err != nil {
			return "", err
		}
		p.mu.Lock()
		p.savedPath = path
		p.mu.Unlock()
		return "Saved " + filepath.Base(path), nil
	})
}

// layout draws the popup and reports whether it should close.
func (p *popup) layout(gtx layout.Context) bool {
	now := gtx.Now
	full := image.Rectangle{Max: gtx.Constraints.Max}

	if p.handleInput(gtx, full) {
		return true
	}
	if p.closeBtn.Clicked(gtx) {
		return true
	}
	if p.menuBtn.Clicked(gtx) {
		p.menuOpen = !p.menuOpen
	}
	if p.copyItem.Clicked(gtx) {
		p.menuOpen = false
		p.copy()
	}
	for _, it := range []struct {
		btn     *widget.Clickable
		outcome Outcome
	}{{&p.trimItem, Trim}, {&p.ocrItem, OCR}, {&p.pinItem, Pin}, {&p.beautyItem, Beautify}} {
		if it.btn.Clicked(gtx) && p.offers(it.outcome) {
			p.outcome = it.outcome
			return true
		}
	}
	if p.saveItem.Clicked(gtx) {
		p.menuOpen = false
		p.save()
	}

	// Auto-close pauses while the user is interacting.
	if p.hovered || p.menuOpen || p.menuBtn.Hovered() || p.closeBtn.Hovered() {
		p.timer.Pause(now)
	} else {
		p.timer.Resume(now)
	}
	if p.timer.Expired(now) {
		return true
	}
	p.scheduleRedraw(gtx, now)

	paint.FillShape(gtx.Ops, popupBgColor, clip.Rect(full).Op())
	p.layoutImage(gtx, full)
	p.layoutVideoBadge(gtx, full)
	p.layoutToast(gtx, full, now)

	// Remaining-time indicator in the mat below the image.
	img := p.imageRect(gtx, full)
	h := max(1, gtx.Dp(2))
	y := img.Max.Y + (full.Max.Y-img.Max.Y-h)/2
	if w := int(float32(img.Dx()) * p.timer.Fraction(now)); w > 0 {
		ui.FillRRect(gtx.Ops, image.Rect(img.Min.X, y, img.Min.X+w, y+h), h/2, ui.Accent)
	}
	ui.StrokeRect(gtx.Ops, full, max(1, gtx.Dp(1)), borderColor)

	p.layoutControls(gtx, full)
	return false
}

func (p *popup) scheduleRedraw(gtx layout.Context, now time.Time) {
	next := now.Add(50 * time.Millisecond) // progress bar animation
	if deadline, ok := p.timer.Deadline(); ok && deadline.Before(next) {
		next = deadline
	}
	gtx.Execute(op.InvalidateCmd{At: next})
}

func (p *popup) handleInput(gtx layout.Context, full image.Rectangle) bool {
	area := clip.Rect(full).Push(gtx.Ops)
	event.Op(gtx.Ops, p)
	area.Pop()
	if !p.focused {
		gtx.Execute(key.FocusCmd{Tag: p})
		p.focused = true
	}
	for {
		ev, ok := gtx.Event(
			pointer.Filter{Target: p, Kinds: pointer.Enter | pointer.Leave | pointer.Move | pointer.Press},
			key.FocusFilter{Target: p}, // required for p to keep keyboard focus
			key.Filter{Focus: p, Name: key.NameEscape},
			key.Filter{Focus: p, Name: "C", Required: key.ModShortcut},
			key.Filter{Focus: p, Name: "S", Required: key.ModShortcut},
			key.Filter{Focus: p, Name: "T", Required: key.ModShortcut},
		)
		if !ok {
			return false
		}
		switch e := ev.(type) {
		case pointer.Event:
			switch e.Kind {
			case pointer.Enter, pointer.Move:
				p.hovered = true
			case pointer.Leave:
				p.hovered = false
			case pointer.Press:
				// A press that reaches the background closes the menu.
				p.menuOpen = false
			}
		case key.Event:
			if e.State != key.Press {
				continue
			}
			switch e.Name {
			case key.NameEscape:
				if !p.menuOpen {
					return true
				}
				p.menuOpen = false
			case "C":
				p.copy()
			case "T":
				if p.offers(Trim) {
					p.outcome = Trim
					return true
				}
			case "S":
				p.save()
			}
		}
	}
}

// imageRect returns where the capture is drawn: fitted (keeping aspect) and
// centred inside the mat, in window pixels.
func (p *popup) imageRect(gtx layout.Context, full image.Rectangle) image.Rectangle {
	area := full.Inset(gtx.Dp(framePadDp))
	scale := min(float32(area.Dx())/float32(p.tsize.X), float32(area.Dy())/float32(p.tsize.Y))
	w, h := int(float32(p.tsize.X)*scale+0.5), int(float32(p.tsize.Y)*scale+0.5)
	origin := image.Pt(area.Min.X+(area.Dx()-w)/2, area.Min.Y+(area.Dy()-h)/2)
	return image.Rectangle{Min: origin, Max: origin.Add(image.Pt(w, h))}
}

// layoutImage draws the capture with rounded corners and a faint edge so it
// reads as a card on the dark mat.
func (p *popup) layoutImage(gtx layout.Context, full image.Rectangle) {
	r := p.imageRect(gtx, full)
	radius := gtx.Dp(imageRadiusDp)
	scale := float32(r.Dx()) / float32(p.tsize.X)

	cl := clip.UniformRRect(r, radius).Push(gtx.Ops)
	aff := f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scale, scale)).Offset(f32.Pt(float32(r.Min.X), float32(r.Min.Y)))
	st := op.Affine(aff).Push(gtx.Ops)
	p.thumb.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	st.Pop()
	cl.Pop()

	edge := clip.Stroke{Path: clip.UniformRRect(r, radius).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}
	paint.FillShape(gtx.Ops, imageEdgeColor, edge.Op())
}

func (p *popup) layoutToast(gtx layout.Context, full image.Rectangle, now time.Time) {
	p.mu.Lock()
	status, until := p.status, p.statusUntil
	p.mu.Unlock()
	if status == "" || !now.Before(until) {
		return
	}
	gtx.Execute(op.InvalidateCmd{At: until})
	pad := image.Pt(gtx.Dp(8), gtx.Dp(4))
	macro := op.Record(gtx.Ops)
	lbl := material.Label(p.th, unit.Sp(12), status)
	lbl.Color = ui.Text
	lbl.MaxLines = 1
	lgtx := gtx
	lgtx.Constraints = layout.Constraints{Max: image.Pt(full.Dx()-gtx.Dp(32), full.Dy())}
	dims := lbl.Layout(lgtx)
	call := macro.Stop()

	size := dims.Size.Add(pad.Mul(2))
	img := p.imageRect(gtx, full)
	pos := image.Pt(img.Min.X+gtx.Dp(6), img.Max.Y-gtx.Dp(6)-size.Y)
	ui.FillRRect(gtx.Ops, image.Rectangle{Min: pos, Max: pos.Add(size)}, gtx.Dp(4), chipColor)
	st := op.Offset(pos.Add(pad)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
}

// layoutControls draws the menu and close buttons in the top-right corner,
// and the dropdown menu when open.
func (p *popup) layoutControls(gtx layout.Context, full image.Rectangle) {
	size := gtx.Dp(menuButtonDp)
	margin := gtx.Dp(framePadDp + 6)
	closeAt := image.Pt(full.Max.X-margin-size, margin)
	menuAt := image.Pt(closeAt.X-gtx.Dp(4)-size, margin)
	p.iconButton(gtx, &p.menuBtn, menuIcon, menuAt, size)
	p.iconButton(gtx, &p.closeBtn, closeIcon, closeAt, size)

	if !p.menuOpen {
		return
	}
	p.mu.Lock()
	saved, busy := p.savedPath != "", p.busy
	p.mu.Unlock()
	saveLabel := "Save"
	if saved {
		saveLabel = "Saved"
	}
	type menuEntry struct {
		btn      *widget.Clickable
		label    string
		shortcut string
		enabled  bool
	}
	items := []menuEntry{
		{&p.copyItem, "Copy", "Ctrl+C", !busy},
		{&p.saveItem, saveLabel, "Ctrl+S", !busy && !saved},
	}
	for _, extra := range []struct {
		outcome  Outcome
		btn      *widget.Clickable
		label    string
		shortcut string
	}{
		{Trim, &p.trimItem, "Trim…", "Ctrl+T"},
		{OCR, &p.ocrItem, "Copy Text", ""},
		{Pin, &p.pinItem, "Pin", ""},
		{Beautify, &p.beautyItem, "Beautify…", ""},
	} {
		if offers(p.item, p.actions, extra.outcome) {
			items = append(items, menuEntry{extra.btn, extra.label, extra.shortcut, !busy})
		}
	}

	itemH, menuW := gtx.Dp(menuItemDp), gtx.Dp(150)
	pad := gtx.Dp(4)
	menu := image.Rectangle{
		Min: image.Pt(full.Max.X-margin-menuW, margin+size+gtx.Dp(4)),
	}
	menu.Max = menu.Min.Add(image.Pt(menuW, len(items)*itemH+2*pad))
	radius := gtx.Dp(6)
	ui.FillRRect(gtx.Ops, menu, radius, ui.Panel)
	paint.FillShape(gtx.Ops, borderColor, clip.Stroke{Path: clip.UniformRRect(menu, radius).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}.Op())

	for i, it := range items {
		r := image.Rectangle{
			Min: image.Pt(menu.Min.X+pad, menu.Min.Y+pad+i*itemH),
			Max: image.Pt(menu.Max.X-pad, menu.Min.Y+pad+(i+1)*itemH),
		}
		p.menuItem(gtx, it.btn, it.label, it.shortcut, it.enabled, r)
	}
}

func (p *popup) iconButton(gtx layout.Context, btn *widget.Clickable, icon *widget.Icon, at image.Point, size int) {
	st := op.Offset(at).Push(gtx.Ops)
	defer st.Pop()
	gtx.Constraints = layout.Exact(image.Pt(size, size))
	btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		bg := chipColor
		if btn.Hovered() {
			bg = chipHover
		}
		paint.FillShape(gtx.Ops, bg, clip.Ellipse{Max: image.Pt(size, size)}.Op(gtx.Ops))
		pointer.CursorPointer.Add(gtx.Ops)
		iconSize := gtx.Dp(16)
		off := op.Offset(image.Pt((size-iconSize)/2, (size-iconSize)/2)).Push(gtx.Ops)
		igtx := gtx
		igtx.Constraints = layout.Exact(image.Pt(iconSize, iconSize))
		icon.Layout(igtx, ui.Text)
		off.Pop()
		return layout.Dimensions{Size: image.Pt(size, size)}
	})
}

func (p *popup) menuItem(gtx layout.Context, btn *widget.Clickable, label, shortcut string, enabled bool, r image.Rectangle) {
	st := op.Offset(r.Min).Push(gtx.Ops)
	defer st.Pop()
	gtx.Constraints = layout.Exact(r.Size())
	if !enabled {
		gtx = gtx.Disabled()
	}
	btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		size := r.Size()
		if enabled && btn.Hovered() {
			ui.FillRRect(gtx.Ops, image.Rectangle{Max: size}, gtx.Dp(4), menuHover)
		}
		fg := ui.Text
		if !enabled {
			fg = ui.TextMuted
		}
		inset := gtx.Dp(10)
		// Each label is measured and centred vertically on its own, so the
		// two text sizes share the row's centre line.
		p.centredLabel(gtx, label, unit.Sp(13), fg, size, func(w int) int { return inset })
		p.centredLabel(gtx, shortcut, unit.Sp(11), ui.TextMuted, size, func(w int) int { return size.X - inset - w })
		return layout.Dimensions{Size: size}
	})
}

// centredLabel draws text vertically centred in a row of the given size;
// x receives the text width and returns its left edge.
func (p *popup) centredLabel(gtx layout.Context, text string, size unit.Sp, c color.NRGBA, row image.Point, x func(w int) int) {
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

// layoutVideoBadge marks recordings with a play symbol and their length.
func (p *popup) layoutVideoBadge(gtx layout.Context, full image.Rectangle) {
	v := p.item.Video
	if v == nil {
		return
	}
	secs := int(v.Duration.Round(time.Second).Seconds())
	label := fmt.Sprintf("▶ %d:%02d", secs/60, secs%60)
	if ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(v.Path), ".")); ext != "" {
		label += "  " + ext
	}
	img := p.imageRect(gtx, full)
	pad := image.Pt(gtx.Dp(8), gtx.Dp(4))
	macro := op.Record(gtx.Ops)
	l := material.Label(p.th, unit.Sp(12), label)
	l.Color = ui.Text
	dims := l.Layout(gtx)
	call := macro.Stop()
	size := dims.Size.Add(pad.Mul(2))
	pos := img.Min.Add(image.Pt(gtx.Dp(6), gtx.Dp(6)))
	ui.FillRRect(gtx.Ops, image.Rectangle{Min: pos, Max: pos.Add(size)}, gtx.Dp(4), chipColor)
	st := op.Offset(pos.Add(pad)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
}

// offers reports whether the menu offers the action that closes the popup
// with outcome.
func (p *popup) offers(o Outcome) bool { return offers(p.item, p.actions, o) }

func offers(item Item, a Actions, o Outcome) bool {
	video := item.Video != nil
	switch o {
	case Trim:
		return video && a.CanTrim
	case OCR:
		return !video && a.CanOCR
	case Pin, Beautify:
		return !video
	default:
		return false
	}
}

// menuItemCount is the number of rows in the dropdown menu.
func menuItemCount(item Item, a Actions) int {
	n := 2 // Copy, Save
	for _, o := range []Outcome{Trim, OCR, Pin, Beautify} {
		if offers(item, a, o) {
			n++
		}
	}
	return n
}
