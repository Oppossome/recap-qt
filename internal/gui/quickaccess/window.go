package quickaccess

import (
	"context"
	"errors"
	"image"
	"image/color"
	"log/slog"
	"sync"
	"time"

	qt "github.com/mappu/miqt/qt6"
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
	// Copied reports that the capture is already on the clipboard.
	Copied bool
	// Video is set for recordings: Copy, Save and drag-out then act on the
	// file.
	Video *Video
}

// Video describes a recording shown in the popup.
type Video struct {
	Path     string
	Duration time.Duration
}

// Converted is a recording after Convert to GIF.
type Converted struct {
	// Path is the GIF the popup now shows.
	Path string
	// SavedPath is the saved GIF, written next to the saved MP4; empty if
	// the recording was not saved.
	SavedPath string
}

// Actions performs the popup's operations; injected so this package does not
// depend on clipboard/output details. Every function runs off the main
// thread, one at a time.
type Actions struct {
	Copy func(ctx context.Context, img image.Image) error
	// Save writes the image and returns the path it was written to.
	Save func(img image.Image) (string, error)
	// CopyFile and SaveFile handle recordings (Video items).
	CopyFile func(ctx context.Context, path string) error
	SaveFile func(path string) (string, error)
	// Reveal shows a saved file in the file manager; nil hides Show.
	Reveal func(path string) error
	// DragFile writes the unsaved capture or recording to a file that
	// outlives the popup, for dragging out; nil allows dragging only once
	// saved.
	DragFile func() (string, error)
	// ConvertGIF converts an MP4 recording; nil hides Convert to GIF.
	ConvertGIF func(ctx context.Context) (Converted, error)
	// CanTrim offers Trim… for recordings; Show then returns Trim.
	CanTrim bool
	// CanOCR offers Copy Text for images; Show then returns OCR. It is
	// false when tesseract is missing.
	CanOCR bool
}

// Options configures the popup.
type Options struct {
	// Slot is the popup's place in the stack; nil takes a new one for this
	// popup only.
	Slot *Slot
	// Timeout is how long the popup stays without interaction.
	Timeout time.Duration
}

const (
	popupWidthDp   = 300
	framePadDp     = 6 // mat around the card
	cardWidthDp    = popupWidthDp - 2*framePadDp
	cardMinDp      = 138 // fits the actions
	cardMaxDp      = 288
	resultDp       = 28  // result line under the card, with its gap
	thumbPixelsMax = 900 // pre-scaled thumbnail width cap (covers 3x HiDPI)
	imageRadiusDp  = 8
	timerBarDp     = 3
	tickMs         = 50 // timer bar animation and auto-close check
)

// timerTrack is the empty part of the timer bar, over the capture.
var timerTrack = color.NRGBA{A: 0x60}

// cardHeightDp sizes the card so the capture keeps its aspect ratio at
// the fixed width, clamped so very wide or tall captures stay usable and
// the actions always fit.
func cardHeightDp(imgW, imgH int) int {
	if imgW <= 0 || imgH <= 0 {
		return cardMinDp
	}
	h := int(float64(cardWidthDp)*float64(imgH)/float64(imgW) + 0.5)
	return max(cardMinDp, min(h, cardMaxDp))
}

// Outcome is how the popup closed.
type Outcome int

// Popup outcomes.
const (
	// Dismissed means closed, timed out or dragged out.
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
	if opts.Slot == nil {
		opts.Slot = NewSlot()
		defer opts.Slot.Release()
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
	backdrop *qt.QImage
	cardH    int
	timer    *dismissTimer

	win *ui.Window
	c   controls

	layered bool // made a layer surface
	placed  bool // offset and index are set
	offset  int  // logical pixels of popups below
	index   int  // position in the stack, from the bottom

	hovered  bool
	keyboard bool // the user pressed a key in the popup
	dragging bool
	pressAt  *qt.QPointF

	busy      bool
	copied    bool
	savedPath string
	dragPath  string // unsaved capture written out for dragging
	result    result

	outcome Outcome // why the popup is closing
	tasks   sync.WaitGroup
}

func newPopup(ctx context.Context, item Item, opts Options, actions Actions, thumb, back *image.RGBA) *popup {
	p := &popup{
		ctx:       ctx,
		item:      item,
		opts:      opts,
		actions:   actions,
		thumb:     ui.QImage(thumb),
		backdrop:  ui.QImage(back),
		cardH:     cardHeightDp(item.Image.Rect.Dx(), item.Image.Rect.Dy()),
		timer:     newDismissTimer(time.Now(), opts.Timeout),
		copied:    item.Copied,
		savedPath: item.SavedPath,
	}
	p.win = ui.NewWindow(ui.WindowOptions{
		Title:       placement.PopupTitle(0),
		Width:       popupWidthDp,
		Height:      p.heightDp(),
		Undecorated: true,
		Fixed:       true,
	})
	// Keep the popup above other windows and out of the task bar.
	p.win.SetWindowFlags(p.win.WindowFlags() | qt.Tool | qt.WindowStaysOnTopHint)
	if !ui.LayerShellSupported() {
		p.win.OnShown(func() { p.placeNative(); p.win.SetFocus() })
	}
	p.win.SetFocusPolicy(qt.StrongFocus)
	p.win.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		painter := ui.NewPainter(p.win.QWidget)
		defer painter.End()
		p.paint(painter, image.Pt(p.win.Width(), p.win.Height()))
	})
	p.win.OnEnterEvent(func(super func(*qt.QEnterEvent), ev *qt.QEnterEvent) {
		super(ev)
		p.hovered = true
		p.sync()
	})
	p.win.OnLeaveEvent(func(super func(*qt.QEvent), ev *qt.QEvent) {
		super(ev)
		p.hovered, p.keyboard = false, false
		p.sync()
	})
	p.win.OnFocusOutEvent(func(super func(*qt.QFocusEvent), ev *qt.QFocusEvent) {
		super(ev)
		p.keyboard = false
		p.sync()
	})
	ui.OnKey(p.win.QWidget, p.handleKey)
	p.dragOut()
	p.buildControls()

	p.win.OnClose(func() { p.opts.Slot.detach(p) })
	p.opts.Slot.attach(p)
	p.win.Every(tickMs, p.tick)
	p.sync()
	if !stack.hidden {
		p.win.Show()
		p.win.SetFocus()
	}
	return p
}

// heightDp is the popup's height: the card in its mat, plus the result
// line once there is one.
func (p *popup) heightDp() int {
	h := p.cardH + 2*framePadDp
	if p.result.text != "" {
		h += resultDp
	}
	return h
}

// place moves the popup offset logical pixels above the bottom margin;
// index is its position in the stack, for the KWin script's title.
func (p *popup) place(offset, index int) {
	if p.placed && offset == p.offset && index == p.index {
		return
	}
	p.placed, p.offset, p.index = true, offset, index
	if ui.LayerShellSupported() {
		anchor := ui.Edges{Left: true, Bottom: true}
		m := ui.Margins{Left: placement.PopupMargin, Bottom: placement.PopupMargin + offset}
		if p.layered {
			ui.SetLayerMargins(p.win.QWidget, anchor, m)
			return
		}
		ui.MakeLayer(p.win.QWidget, ui.LayerOptions{
			Namespace: "goshot-quick-access",
			Anchor:    anchor,
			Margins:   m,
			Keyboard:  ui.KeyboardOnDemand,
		})
		p.layered = true
		return
	}
	p.win.SetWindowTitle(placement.PopupTitle(index))
	if p.win.IsVisible() {
		p.placeNative()
	}
}

// placeNative positions the popup where layer-shell is unavailable (X11,
// Windows, compositors with the KWin script or none).
func (p *popup) placeNative() {
	scale := float32(p.win.DevicePixelRatioF())
	err := placement.PlacePopup(ui.NativeHandle(p.win.QWidget), p.offset, scale)
	switch {
	case err == nil:
	case errors.Is(err, placement.ErrCompositorPlaced):
		slog.Debug("quick access popup placed by compositor")
	default:
		slog.Warn("could not position quick access popup", "err", err)
	}
}

// resize applies a new height and moves the popups above.
func (p *popup) resize() {
	h := p.heightDp()
	if h == p.win.Height() {
		return
	}
	p.win.SetFixedSize2(popupWidthDp, h)
	p.layoutControls()
	if !ui.LayerShellSupported() && p.win.IsVisible() {
		// Positioned by its top-left corner: keep the bottom edge in place.
		p.placeNative()
	}
	restack()
}

// paused reports whether the timer stands still: while the user is
// looking at or using the popup, while an action runs, while an error
// waits to be read and while the popup is hidden.
func (p *popup) paused() bool {
	return p.hovered || p.keyboard || p.dragging || p.busy || p.result.failed || !p.win.IsVisible()
}

// tick animates the timer bar and the busy spinner and closes the popup
// once the timer runs out.
func (p *popup) tick() bool {
	now := time.Now()
	if p.busy {
		p.c.resultIcon.Update()
	}
	if p.paused() {
		p.timer.Pause(now)
		return true
	}
	p.timer.Resume(now)
	if p.timer.Expired(now) {
		p.win.Close()
		return false
	}
	// Only the timer bar moves.
	bar := p.timerRect()
	p.win.Update2(bar.Min.X, bar.Min.Y, bar.Dx(), bar.Dy())
	return true
}

// restartTimer gives the user the full timeout again after an action.
func (p *popup) restartTimer() {
	p.timer = newDismissTimer(time.Now(), p.opts.Timeout)
}

// closed reports whether the window has closed.
func (p *popup) closed() bool {
	select {
	case <-p.win.Done():
		return true
	default:
		return false
	}
}

// keyAction is what a key press does in the popup.
type keyAction int

const (
	keyNone keyAction = iota
	keyClose
	keyCopy
	keySave
	keyTrim
	keyOCR
	keyEdit
	keyPin
	keyGIF
)

// popupKey maps a key press to an action.
func popupKey(k ui.Key) keyAction {
	if k.Code == qt.Key_Escape && k.Plain() {
		return keyClose
	}
	if !k.Ctrl() || k.Mods&qt.AltModifier != 0 {
		return keyNone
	}
	if k.Shift() {
		if k.Code == qt.Key_C {
			return keyOCR
		}
		return keyNone
	}
	switch k.Code {
	case qt.Key_C:
		return keyCopy
	case qt.Key_S:
		return keySave
	case qt.Key_T:
		return keyTrim
	case qt.Key_E:
		return keyEdit
	case qt.Key_P:
		return keyPin
	case qt.Key_G:
		return keyGIF
	default:
		return keyNone
	}
}

func (p *popup) handleKey(k ui.Key) bool {
	action := popupKey(k)
	if action == keyNone {
		return false
	}
	// Using the keyboard shows the actions, as hovering does.
	p.keyboard = true
	p.sync()
	switch action {
	case keyClose:
		p.win.Close()
	case keyCopy:
		p.copy()
	case keySave:
		p.saveOrReveal()
	case keyTrim:
		p.finish(Trim)
	case keyOCR:
		p.finish(OCR)
	case keyEdit:
		p.finish(Edit)
	case keyPin:
		p.finish(Pin)
	case keyGIF:
		p.convert()
	}
	return true
}

// finish closes the popup with an outcome it offers.
func (p *popup) finish(o Outcome) {
	if p.busy || !offers(p.item, p.actions, o) {
		return
	}
	p.outcome = o
	p.win.Close()
}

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

// fitSize scales (w,h) to fit within (bw,bh) keeping aspect, never upscaling.
func fitSize(w, h, bw, bh int) (int, int) {
	scale := min(1, min(float64(bw)/float64(w), float64(bh)/float64(h)))
	return max(1, int(float64(w)*scale+0.5)), max(1, int(float64(h)*scale+0.5))
}

func thumbnail(src *image.RGBA) *image.RGBA {
	b := src.Bounds()
	w, h := fitSize(b.Dx(), b.Dy(), thumbPixelsMax, thumbPixelsMax*cardMaxDp/cardWidthDp)
	if w == b.Dx() && h == b.Dy() {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Rect, src, b, xdraw.Src, nil)
	return dst
}

// cardRect is the rounded card inside the mat: the backdrop fills it and
// the capture is fitted into it.
func (p *popup) cardRect() image.Rectangle {
	return image.Rect(framePadDp, framePadDp, popupWidthDp-framePadDp, framePadDp+p.cardH)
}

// timerRect is the timer bar along the card's bottom edge.
func (p *popup) timerRect() image.Rectangle {
	card := p.cardRect()
	return image.Rect(card.Min.X, card.Max.Y-timerBarDp, card.Max.X, card.Max.Y)
}

// imageRect returns where the capture is drawn: fitted (keeping aspect) and
// centred inside the card.
func imageRect(card image.Rectangle, thumb image.Point) image.Rectangle {
	scale := min(float64(card.Dx())/float64(thumb.X), float64(card.Dy())/float64(thumb.Y))
	w, h := int(float64(thumb.X)*scale+0.5), int(float64(thumb.Y)*scale+0.5)
	origin := image.Pt(card.Min.X+(card.Dx()-w)/2, card.Min.Y+(card.Dy()-h)/2)
	return image.Rectangle{Min: origin, Max: origin.Add(image.Pt(w, h))}
}

// paint draws the mat, the blurred backdrop, the capture, the scrim under
// the actions and the timer bar.
func (p *popup) paint(painter *qt.QPainter, size image.Point) {
	pal := ui.Colors()
	ui.FillRect(painter, image.Rectangle{Max: size}, pal.Bg)
	card := p.cardRect()
	painter.SetRenderHint(qt.QPainter__SmoothPixmapTransform)

	// The backdrop is stretched over the card, so captures with a different
	// aspect ratio are not surrounded by empty space.
	paintIn(painter, p.backdrop, card)

	// The capture, with rounded corners and a faint edge so it reads as a
	// card on the backdrop.
	r := imageRect(card, image.Pt(p.thumb.Width(), p.thumb.Height()))
	paintIn(painter, p.thumb, r)
	ui.StrokeRRect(painter, r, imageRadiusDp, pal.Border)

	ui.ClipRRect(painter, card, imageRadiusDp)
	if p.actionsShown() {
		ui.FillRect(painter, card, ui.WithAlpha(pal.Bg, 0.58))
	}
	// The remaining time as a thin bar along the card's bottom edge.
	track := p.timerRect()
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
