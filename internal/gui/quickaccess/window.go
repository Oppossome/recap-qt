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

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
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
	framePadDp       = 6   // dark mat around the image
	imageRadiusDp    = 8
	controlMarginDp  = framePadDp + 6 // inset of the control pill from the edges
	menuButtonDp     = 28
	pillPadDp        = 3 // padding inside the control pill
	menuGapDp        = 6 // between the control pill and the dropdown
	menuItemDp       = 30
	menuWidthDp      = 180
	menuPadDp        = 4
	menuSepDp        = 9 // separator row between Copy/Save and the rest
	timerBarDp       = 3
	tickMs           = 50 // timer bar animation and auto-close check
)

// timerTrack is the empty part of the timer bar, over the capture.
var timerTrack = color.NRGBA{A: 0x60}

// popupHeightDp sizes the popup so the image, inside its mat, keeps its
// aspect ratio at a fixed width, clamped so very wide or tall captures
// stay usable and the dropdown menu always fits.
func popupHeightDp(imgW, imgH, menuItems int) int {
	minH := max(popupMinHeightDp, menuBottomDp(menuItems)+framePadDp)
	if imgW <= 0 || imgH <= 0 {
		return minH
	}
	inner := float64(popupWidthDp - 2*framePadDp)
	h := int(inner*float64(imgH)/float64(imgW)+0.5) + 2*framePadDp
	return max(minH, min(h, popupMaxHeightDp))
}

// menuTopDp is where the dropdown menu starts, below the control pill.
const menuTopDp = controlMarginDp + menuButtonDp + 2*pillPadDp + menuGapDp

// menuBottomDp is where a menu of n items ends: rows, padding and, when
// there are actions beyond Copy and Save, the separator.
func menuBottomDp(n int) int {
	h := menuTopDp + n*menuItemDp + 2*menuPadDp
	if n > 2 {
		h += menuSepDp
	}
	return h
}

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
	thumb := thumbnail(item.Image)
	back := backdrop(thumb)
	p := ui.Call(func() *popup { return newPopup(ctx, item, opts, actions, thumb, back) })
	p.win.Wait(ctx)
	p.tasks.Wait()
	return p.outcome, nil
}

// popup is only touched on the GTK main thread; background actions report
// back through ui.Post.
type popup struct {
	ctx      context.Context
	item     Item
	opts     Options
	actions  Actions
	thumb    *cairo.Surface
	backdrop *cairo.Surface
	timer    *dismissTimer

	thumbPat *cairo.Pattern
	backPat  *cairo.Pattern

	win     *ui.Window
	canvas  *gtk.DrawingArea
	pill    *gtk.Box
	menuBtn *gtk.ToggleButton
	menu    *gtk.Box
	toast   *ui.Toast
	// menuKey is the state the menu rows were built for.
	menuKey menuKey

	hovered   bool
	outcome   Outcome // why the popup is closing
	tasks     sync.WaitGroup
	savedPath string
	busy      bool
}

func newPopup(ctx context.Context, item Item, opts Options, actions Actions, thumb, back *image.RGBA) *popup {
	p := &popup{
		ctx:       ctx,
		item:      item,
		opts:      opts,
		actions:   actions,
		thumb:     ui.Surface(thumb),
		backdrop:  ui.Surface(back),
		timer:     newDismissTimer(time.Now(), opts.Timeout),
		savedPath: item.SavedPath,
	}
	p.thumbPat = ui.SurfacePattern(p.thumb, cairo.FilterGood)
	p.backPat = ui.SurfacePattern(p.backdrop, cairo.FilterBilinear)
	height := popupHeightDp(item.Image.Rect.Dx(), item.Image.Rect.Dy(), menuItemCount(item, actions))
	p.win = ui.NewWindow(ui.WindowOptions{
		Title:       placement.PopupTitle(opts.Slot),
		Width:       popupWidthDp,
		Height:      height,
		Undecorated: true,
		Fixed:       true,
	})
	p.win.SetSizeRequest(popupWidthDp, height)
	if ui.LayerShellSupported() {
		ui.MakeLayer(p.win.Window, ui.LayerOptions{
			Namespace: "goshot-quick-access",
			Anchor:    ui.Edges{Left: true, Bottom: true},
			Margins: ui.Margins{
				Left:   placement.PopupMargin,
				Bottom: placement.PopupMargin + opts.Slot*(height+placement.PopupGap),
			},
			Keyboard: ui.KeyboardOnDemand,
		})
	} else {
		p.win.ConnectMap(p.place)
	}

	p.canvas = gtk.NewDrawingArea()
	p.canvas.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) { p.draw(cr, image.Pt(w, h)) })
	p.canvas.SetFocusable(true)
	click := gtk.NewGestureClick()
	click.ConnectPressed(func(int, float64, float64) { p.closeMenu() }) // a press on the background closes the menu
	p.canvas.AddController(click)

	overlay := gtk.NewOverlay()
	overlay.SetChild(p.canvas)
	if badge := p.videoBadge(); badge != nil {
		overlay.AddOverlay(badge)
	}
	p.toast = ui.NewToast(p.win, true)
	p.toast.SetHAlign(gtk.AlignCenter)
	p.toast.SetVAlign(gtk.AlignEnd)
	p.toast.SetMarginBottom(framePadDp + timerBarDp + 8)
	overlay.AddOverlay(p.toast)
	overlay.AddOverlay(p.controlPill())
	p.menu = p.buildMenu()
	overlay.AddOverlay(p.menu)
	p.win.SetChild(overlay)

	// Auto-close pauses while the user is interacting.
	motion := gtk.NewEventControllerMotion()
	motion.ConnectEnter(func(float64, float64) { p.setHovered(true) })
	motion.ConnectLeave(func() { p.setHovered(false) })
	p.win.AddController(motion)
	ui.OnKey(&p.win.Widget, true, p.handleKey)

	p.win.Every(tickMs, p.tick)
	p.syncControls()
	p.win.Present()
	return p
}

// place positions the popup where layer-shell is unavailable (X11,
// Windows, compositors with the KWin script or none).
func (p *popup) place() {
	scale := float32(1)
	if s := p.win.Surface(); s != nil {
		scale = float32(gdk.BaseSurface(s).Scale())
	}
	err := placement.PlacePopup(ui.NativeHandle(p.win.Window), p.opts.Slot, scale)
	switch {
	case err == nil:
	case errors.Is(err, placement.ErrCompositorPlaced):
		slog.Debug("quick access popup placed by compositor")
	default:
		slog.Warn("could not position quick access popup", "err", err)
	}
	p.canvas.GrabFocus()
}

// tick animates the timer bar and closes the popup once it runs out. The
// bar stands still while paused, so nothing is redrawn then.
func (p *popup) tick() bool {
	now := time.Now()
	if p.hovered || p.menuOpen() {
		p.timer.Pause(now)
		return true
	}
	p.timer.Resume(now)
	if p.timer.Expired(now) {
		p.win.Close()
		return false
	}
	p.canvas.QueueDraw()
	return true
}

func (p *popup) setHovered(h bool) {
	p.hovered = h
	p.syncControls()
}

// menuOpen reports whether the dropdown is open: the ☰ toggle holds that
// state.
func (p *popup) menuOpen() bool { return p.menuBtn.Active() }

// closeMenu closes the dropdown; the toggle's handler syncs.
func (p *popup) closeMenu() { p.menuBtn.SetActive(false) }

// syncControls shows the corner controls only while the pointer is over
// the popup or the menu is open, so the capture stays clean.
func (p *popup) syncControls() {
	open := p.menuOpen()
	p.pill.SetVisible(p.hovered || open)
	p.menu.SetVisible(open)
	if open {
		p.fillMenu()
	}
}

// keyAction is what a key press does in the popup.
type keyAction int

const (
	keyNone keyAction = iota
	keyCloseMenu
	keyClose
	keyCopy
	keySave
	keyTrim
)

// popupKey maps a key press to an action.
func popupKey(k ui.Key, menuOpen bool) keyAction {
	if k.Val == gdk.KEY_Escape && k.Plain() {
		if menuOpen {
			return keyCloseMenu
		}
		return keyClose
	}
	if !k.Ctrl() {
		return keyNone
	}
	switch k.Val {
	case gdk.KEY_c:
		return keyCopy
	case gdk.KEY_s:
		return keySave
	case gdk.KEY_t:
		return keyTrim
	default:
		return keyNone
	}
}

func (p *popup) handleKey(k ui.Key) bool {
	switch popupKey(k, p.menuOpen()) {
	case keyCloseMenu:
		p.closeMenu()
	case keyClose:
		p.win.Close()
	case keyCopy:
		p.copy()
	case keySave:
		p.save()
	case keyTrim:
		p.finish(Trim)
	case keyNone:
		return false
	}
	return true
}

// finish closes the popup with an outcome the menu offers.
func (p *popup) finish(o Outcome) {
	if !p.offers(o) {
		return
	}
	p.outcome = o
	p.win.Close()
}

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

// run executes an action off the main thread and shows its outcome as a
// short-lived toast.
func (p *popup) run(fn func() (string, error)) {
	if p.busy {
		return
	}
	p.busy = true
	p.syncControls()
	p.tasks.Add(1)
	go func() {
		defer p.tasks.Done()
		msg, err := fn()
		if err != nil {
			slog.Error("quick access action failed", "err", err)
			msg = "Error: " + err.Error()
		}
		ui.Post(func() {
			p.busy = false
			p.toast.Show(msg)
			p.syncControls()
		})
	}()
}

func (p *popup) copy() {
	p.closeMenu()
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
	p.closeMenu()
	if p.savedPath != "" {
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
		ui.Post(func() { p.savedPath = path; p.syncControls() })
		return "Saved " + filepath.Base(path), nil
	})
}

// cardRect is the rounded card inside the mat: the backdrop fills it and
// the capture is fitted into it.
func cardRect(full image.Rectangle) image.Rectangle {
	return full.Inset(framePadDp)
}

// imageRect returns where the capture is drawn: fitted (keeping aspect) and
// centred inside the card.
func imageRect(full image.Rectangle, thumb image.Point) image.Rectangle {
	area := cardRect(full)
	scale := min(float64(area.Dx())/float64(thumb.X), float64(area.Dy())/float64(thumb.Y))
	w, h := int(float64(thumb.X)*scale+0.5), int(float64(thumb.Y)*scale+0.5)
	origin := image.Pt(area.Min.X+(area.Dx()-w)/2, area.Min.Y+(area.Dy()-h)/2)
	return image.Rectangle{Min: origin, Max: origin.Add(image.Pt(w, h))}
}

// draw paints the mat, the blurred backdrop, the capture and the timer bar.
func (p *popup) draw(cr *cairo.Context, size image.Point) {
	full := image.Rectangle{Max: size}
	ui.FillRect(cr, full, ui.Colors().Bg)
	card := cardRect(full)

	// The backdrop is stretched over the card, so captures with a different
	// aspect ratio are not surrounded by empty space.
	paintIn(cr, p.backPat, backdropPx, backdropPx, card)

	// The capture, with rounded corners and a faint edge so it reads as a
	// card on the backdrop.
	tsize := image.Pt(p.thumb.Width(), p.thumb.Height())
	r := imageRect(full, tsize)
	paintIn(cr, p.thumbPat, tsize.X, tsize.Y, r)
	ui.StrokeRRect(cr, r, imageRadiusDp, ui.Colors().Border)

	// The remaining time as a thin bar along the card's bottom edge.
	ui.ClipRRect(cr, card, imageRadiusDp)
	track := image.Rect(card.Min.X, card.Max.Y-timerBarDp, card.Max.X, card.Max.Y)
	ui.FillRect(cr, track, timerTrack)
	if w := int(float32(track.Dx()) * p.timer.Fraction(time.Now())); w > 0 {
		ui.FillRect(cr, image.Rect(track.Min.X, track.Min.Y, track.Min.X+w, track.Max.Y), ui.Colors().Accent)
	}
	cr.Restore()
}

// videoBadge marks recordings with a play symbol and their length.
func (p *popup) videoBadge() *gtk.Label {
	v := p.item.Video
	if v == nil {
		return nil
	}
	secs := int(v.Duration.Round(time.Second).Seconds())
	text := fmt.Sprintf("▶ %d:%02d", secs/60, secs%60)
	if ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(v.Path), ".")); ext != "" {
		text += "  " + ext
	}
	l := gtk.NewLabel(text)
	l.AddCSSClass("chip")
	l.AddCSSClass("pill")
	l.SetHAlign(gtk.AlignStart)
	l.SetVAlign(gtk.AlignStart)
	l.SetMarginStart(framePadDp + 8)
	l.SetMarginTop(framePadDp + 8)
	l.SetCanTarget(false)
	return l
}

// controlPill builds the ☰ and ✕ buttons in the top-right corner.
func (p *popup) controlPill() *gtk.Box {
	p.menuBtn = gtk.NewToggleButton()
	p.menuBtn.SetChild(ui.NewIcon(icons.NavigationMenu, 16, ui.Colors().Fg))
	p.menuBtn.SetTooltipText("Actions")
	p.menuBtn.ConnectToggled(p.syncControls)

	closeBtn := gtk.NewButton()
	closeBtn.SetChild(ui.NewIcon(icons.NavigationClose, 16, ui.Colors().Fg))
	closeBtn.SetTooltipText("Close")
	closeBtn.AddCSSClass("close")
	closeBtn.ConnectClicked(p.win.Close)

	p.pill = gtk.NewBox(gtk.OrientationHorizontal, 2)
	p.pill.AddCSSClass("qa-pill")
	p.pill.SetHAlign(gtk.AlignEnd)
	p.pill.SetVAlign(gtk.AlignStart)
	p.pill.SetMarginTop(controlMarginDp)
	p.pill.SetMarginEnd(controlMarginDp)
	for _, b := range []*gtk.Widget{&p.menuBtn.Widget, &closeBtn.Widget} {
		b.AddCSSClass("circular")
		b.AddCSSClass("flat")
		b.SetSizeRequest(menuButtonDp, menuButtonDp)
		b.SetFocusOnClick(false)
		b.SetCursor(ui.Cursor("pointer"))
		p.pill.Append(b)
	}
	return p.pill
}

// buildMenu creates the dropdown below the control pill, right-aligned
// with it. fillMenu adds its rows.
func (p *popup) buildMenu() *gtk.Box {
	menu := gtk.NewBox(gtk.OrientationVertical, 0)
	menu.AddCSSClass("qa-menu")
	menu.SetHAlign(gtk.AlignEnd)
	menu.SetVAlign(gtk.AlignStart)
	menu.SetMarginTop(menuTopDp)
	menu.SetMarginEnd(controlMarginDp)
	menu.SetSizeRequest(menuWidthDp, -1)
	menu.SetVisible(false)
	return menu
}

// menuEntry is one row of the dropdown menu.
type menuEntry struct {
	icon     []byte
	label    string
	shortcut string
	enabled  bool
	do       func()
}

// menuEntries lists the dropdown rows: Copy and Save first, then the
// actions this item offers.
func (p *popup) menuEntries() []menuEntry {
	saved, busy := p.savedPath != "", p.busy
	save := menuEntry{icons.ContentSave, "Save", "Ctrl+S", !busy && !saved, p.save}
	if saved {
		save.icon, save.label = icons.ActionDone, "Saved"
	}
	items := []menuEntry{{icons.ContentContentCopy, "Copy", "Ctrl+C", !busy, p.copy}, save}
	for _, extra := range []struct {
		outcome Outcome
		entry   menuEntry
	}{
		{Trim, menuEntry{icons.ContentContentCut, "Trim…", "Ctrl+T", !busy, nil}},
		{OCR, menuEntry{icons.EditorTextFields, "Copy Text", "", !busy, nil}},
		{Pin, menuEntry{icons.MapsPlace, "Pin", "", !busy, nil}},
		{Beautify, menuEntry{icons.ImagePalette, "Beautify…", "", !busy, nil}},
	} {
		if p.offers(extra.outcome) {
			o := extra.outcome
			extra.entry.do = func() { p.finish(o) }
			items = append(items, extra.entry)
		}
	}
	return items
}

// menuKey is what the menu rows show besides the fixed actions.
type menuKey struct {
	built, busy, saved bool
}

// fillMenu builds the dropdown rows when what they show changed; a
// separator splits Copy and Save from the other actions.
func (p *popup) fillMenu() {
	key := menuKey{built: true, busy: p.busy, saved: p.savedPath != ""}
	if key == p.menuKey {
		return
	}
	p.menuKey = key
	for child := p.menu.FirstChild(); child != nil; child = p.menu.FirstChild() {
		p.menu.Remove(child)
	}
	for i, e := range p.menuEntries() {
		if i == 2 {
			sep := gtk.NewSeparator(gtk.OrientationHorizontal)
			sep.SetMarginTop(4)
			sep.SetMarginBottom(4)
			sep.SetMarginStart(6)
			sep.SetMarginEnd(6)
			p.menu.Append(sep)
		}
		row := ui.NewMenuRow(e.icon, e.label, e.shortcut, e.enabled)
		row.SetSizeRequest(-1, menuItemDp)
		row.ConnectClicked(e.do)
		p.menu.Append(row)
	}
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

// paintIn draws a pattern of a w×h source stretched over r with the
// card's rounded corners. The patterns are made once per popup, as this
// runs on every timer tick.
func paintIn(cr *cairo.Context, pat *cairo.Pattern, w, h int, r image.Rectangle) {
	ui.ClipRRect(cr, r, imageRadiusDp)
	cr.Translate(float64(r.Min.X), float64(r.Min.Y))
	cr.Scale(float64(r.Dx())/float64(w), float64(r.Dy())/float64(h))
	cr.SetSource(pat)
	cr.Paint()
	cr.Restore()
}
