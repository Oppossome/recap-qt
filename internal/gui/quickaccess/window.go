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

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"
	xdraw "golang.org/x/image/draw"

	"github.com/Oppossome/goshot/internal/gui/kit"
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
	// Edit means the user chose Edit… on an image: annotate and beautify.
	Edit
)

// Show displays the popup and blocks until it is dismissed or the user picks
// an action that needs another window (Trim, OCR, Pin, Edit).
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

// popup is only touched on the main thread; background actions report back
// through ui.Post.
type popup struct {
	ctx      context.Context
	item     Item
	opts     Options
	actions  Actions
	thumb    *qt.QImage
	thumbSz  image.Point
	backdrop *qt.QImage
	timer    *dismissTimer

	win     *ui.Window
	pill    *qt.QFrame
	menuBtn *qt.QToolButton
	menu    *kit.Menu
	toast   *kit.Toast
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
		thumb:     ui.QImage(thumb),
		thumbSz:   thumb.Rect.Size(),
		backdrop:  ui.QImage(back),
		timer:     newDismissTimer(time.Now(), opts.Timeout),
		savedPath: item.SavedPath,
	}
	height := popupHeightDp(item.Image.Rect.Dx(), item.Image.Rect.Dy(), menuItemCount(item, actions))
	p.win = ui.NewWindow(ui.WindowOptions{
		Title:       placement.PopupTitle(opts.Slot),
		Width:       popupWidthDp,
		Height:      height,
		Undecorated: true,
		Fixed:       true,
	})
	// Keep the popup above other windows and out of the task bar.
	p.win.SetWindowFlags(p.win.WindowFlags() | qt.Tool | qt.WindowStaysOnTopHint)
	if ui.LayerShellSupported() {
		ui.MakeLayer(p.win.QWidget, ui.LayerOptions{
			Namespace: "goshot-quick-access",
			Anchor:    ui.Edges{Left: true, Bottom: true},
			Margins: ui.Margins{
				Left:   placement.PopupMargin,
				Bottom: placement.PopupMargin + opts.Slot*(height+placement.PopupGap),
			},
			Keyboard: ui.KeyboardOnDemand,
		})
	} else {
		p.win.OnShown(p.place)
	}
	p.win.SetFocusPolicy(qt.StrongFocus)
	p.win.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		painter := ui.NewPainter(p.win.QWidget)
		defer painter.End()
		p.paint(painter, image.Pt(p.win.Width(), p.win.Height()))
	})
	// A press on the background closes the menu.
	p.win.OnMousePressEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) { p.closeMenu() })
	// Auto-close pauses while the user is interacting.
	p.win.OnEnterEvent(func(super func(*qt.QEnterEvent), ev *qt.QEnterEvent) {
		super(ev)
		p.setHovered(true)
	})
	p.win.OnLeaveEvent(func(super func(*qt.QEvent), ev *qt.QEvent) {
		super(ev)
		p.setHovered(false)
	})
	ui.OnKey(p.win.QWidget, p.handleKey)

	p.videoBadge()
	p.toast = kit.NewToast(p.win.QWidget, framePadDp+timerBarDp+8)
	p.controlPill()
	p.menu = kit.NewMenu(p.win.QWidget, menuWidthDp)

	p.win.Every(tickMs, p.tick)
	p.syncControls()
	p.win.Show()
	p.win.SetFocus()
	return p
}

// place positions the popup where layer-shell is unavailable (X11,
// Windows, compositors with the KWin script or none).
func (p *popup) place() {
	scale := float32(p.win.DevicePixelRatioF())
	err := placement.PlacePopup(ui.NativeHandle(p.win.QWidget), p.opts.Slot, scale)
	switch {
	case err == nil:
	case errors.Is(err, placement.ErrCompositorPlaced):
		slog.Debug("quick access popup placed by compositor")
	default:
		slog.Warn("could not position quick access popup", "err", err)
	}
	p.win.SetFocus()
}

// tick animates the timer bar and closes the popup once it runs out. The
// bar stands still while paused, so nothing is repainted then.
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
	p.win.Update()
	return true
}

func (p *popup) setHovered(h bool) {
	p.hovered = h
	p.syncControls()
}

// menuOpen reports whether the dropdown is open: the ☰ toggle holds that
// state.
func (p *popup) menuOpen() bool { return p.menuBtn.IsChecked() }

// closeMenu closes the dropdown.
func (p *popup) closeMenu() {
	p.menuBtn.SetChecked(false)
	p.syncControls()
}

// syncControls shows the corner controls only while the pointer is over
// the popup or the menu is open, so the capture stays clean.
func (p *popup) syncControls() {
	open := p.menuOpen()
	p.pill.SetVisible(p.hovered || open)
	if open {
		p.fillMenu()
		p.menu.Move(p.win.Width()-controlMarginDp-p.menu.Width(), menuTopDp)
		p.menu.Raise()
	}
	p.menu.SetVisible(open)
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
	if k.Code == qt.Key_Escape && k.Plain() {
		if menuOpen {
			return keyCloseMenu
		}
		return keyClose
	}
	if !k.Ctrl() {
		return keyNone
	}
	switch k.Code {
	case qt.Key_C:
		return keyCopy
	case qt.Key_S:
		return keySave
	case qt.Key_T:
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

// paint draws the mat, the blurred backdrop, the capture and the timer bar.
func (p *popup) paint(painter *qt.QPainter, size image.Point) {
	pal := ui.Colors()
	full := image.Rectangle{Max: size}
	ui.FillRect(painter, full, pal.Bg)
	card := cardRect(full)
	painter.SetRenderHint(qt.QPainter__SmoothPixmapTransform)

	// The backdrop is stretched over the card, so captures with a different
	// aspect ratio are not surrounded by empty space.
	paintIn(painter, p.backdrop, card)

	// The capture, with rounded corners and a faint edge so it reads as a
	// card on the backdrop.
	r := imageRect(full, p.thumbSz)
	paintIn(painter, p.thumb, r)
	ui.StrokeRRect(painter, r, imageRadiusDp, pal.Border)

	// The remaining time as a thin bar along the card's bottom edge.
	ui.ClipRRect(painter, card, imageRadiusDp)
	track := image.Rect(card.Min.X, card.Max.Y-timerBarDp, card.Max.X, card.Max.Y)
	ui.FillRect(painter, track, timerTrack)
	if w := int(float32(track.Dx()) * p.timer.Fraction(time.Now())); w > 0 {
		ui.FillRect(painter, image.Rect(track.Min.X, track.Min.Y, track.Min.X+w, track.Max.Y), pal.Accent)
	}
	painter.Restore()
}

// paintIn draws img stretched over r with the card's rounded corners.
func paintIn(painter *qt.QPainter, img *qt.QImage, r image.Rectangle) {
	ui.ClipRRect(painter, r, imageRadiusDp)
	painter.DrawImage6(ui.QRect(r), img)
	painter.Restore()
}

// videoBadge marks recordings with a play symbol and their length.
func (p *popup) videoBadge() {
	v := p.item.Video
	if v == nil {
		return
	}
	secs := int(v.Duration.Round(time.Second).Seconds())
	text := fmt.Sprintf("▶ %d:%02d", secs/60, secs%60)
	if ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(v.Path), ".")); ext != "" {
		text += "  " + ext
	}
	l := kit.Badge(text)
	l.SetParent(p.win.QWidget)
	l.AdjustSize()
	l.Move(framePadDp+8, framePadDp+8)
}

// controlPill builds the ☰ and ✕ buttons in the top-right corner.
func (p *popup) controlPill() {
	fg := ui.Colors().Fg
	button := func(icon []byte, tip, name string) *qt.QToolButton {
		b := qt.NewQToolButton2()
		kit.Name(b.QObject, name)
		b.SetIcon(ui.Icon(icon, 16, fg))
		b.SetToolTip(tip)
		b.SetFixedSize2(menuButtonDp, menuButtonDp)
		b.SetFocusPolicy(qt.NoFocus)
		ui.SetCursor(b.QWidget, qt.PointingHandCursor)
		return b
	}
	p.menuBtn = button(icons.NavigationMenu, "Actions", "kitPillButton")
	p.menuBtn.SetCheckable(true)
	p.menuBtn.OnToggled(func(bool) { p.syncControls() })
	closeBtn := button(icons.NavigationClose, "Close", "kitPillClose")
	closeBtn.OnClicked(func() { p.win.Close() })

	p.pill = qt.NewQFrame(p.win.QWidget)
	kit.Name(p.pill.QObject, "kitPill")
	l := qt.NewQHBoxLayout(p.pill.QWidget)
	l.SetContentsMargins(pillPadDp, pillPadDp, pillPadDp, pillPadDp)
	l.SetSpacing(2)
	l.AddWidget(p.menuBtn.QWidget)
	l.AddWidget(closeBtn.QWidget)
	p.pill.AdjustSize()
	p.pill.Move(popupWidthDp-controlMarginDp-p.pill.Width(), controlMarginDp)
}

// menuEntries lists the dropdown rows: Copy and Save first, then the
// actions this item offers.
func (p *popup) menuEntries() []kit.MenuItem {
	saved, busy := p.savedPath != "", p.busy
	save := kit.MenuItem{Icon: icons.ContentSave, Label: "Save", Shortcut: "Ctrl+S", Enabled: !busy && !saved, Do: p.save}
	if saved {
		save.Icon, save.Label = icons.ActionDone, "Saved"
	}
	items := []kit.MenuItem{{Icon: icons.ContentContentCopy, Label: "Copy", Shortcut: "Ctrl+C", Enabled: !busy, Do: p.copy}, save}
	for _, extra := range []struct {
		outcome Outcome
		entry   kit.MenuItem
	}{
		{Trim, kit.MenuItem{Icon: icons.ContentContentCut, Label: "Trim…", Shortcut: "Ctrl+T", Enabled: !busy}},
		{OCR, kit.MenuItem{Icon: icons.EditorTextFields, Label: "Copy Text", Enabled: !busy}},
		{Pin, kit.MenuItem{Icon: icons.MapsPlace, Label: "Pin", Enabled: !busy}},
		{Edit, kit.MenuItem{Icon: icons.ImageEdit, Label: "Edit…", Enabled: !busy}},
	} {
		if p.offers(extra.outcome) {
			o := extra.outcome
			extra.entry.Do = func() { p.finish(o) }
			// A separator splits Copy and Save from the other actions.
			extra.entry.Separator = len(items) == 2
			items = append(items, extra.entry)
		}
	}
	return items
}

// menuKey is what the menu rows show besides the fixed actions.
type menuKey struct {
	built, busy, saved bool
}

// fillMenu builds the dropdown rows when what they show changed.
func (p *popup) fillMenu() {
	key := menuKey{built: true, busy: p.busy, saved: p.savedPath != ""}
	if key == p.menuKey {
		return
	}
	p.menuKey = key
	p.menu.SetItems(p.menuEntries(), menuItemDp)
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
	case Pin, Edit:
		return !video
	default:
		return false
	}
}

// menuItemCount is the number of rows in the dropdown menu.
func menuItemCount(item Item, a Actions) int {
	n := 2 // Copy, Save
	for _, o := range []Outcome{Trim, OCR, Pin, Edit} {
		if offers(item, a, o) {
			n++
		}
	}
	return n
}
