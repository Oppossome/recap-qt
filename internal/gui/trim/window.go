package trim

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log/slog"
	"time"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/ui"
	"github.com/Oppossome/goshot/internal/platform/record"
)

// WindowTitle identifies the trim window.
const WindowTitle = "goshot trim"

// Options describes the recording to trim.
type Options struct {
	Path     string
	Duration time.Duration
	// Size is the video's pixel size (for the preview aspect ratio).
	Size image.Point
	FPS  int
}

// Show opens the trim window and blocks until it closes. ok is true when
// the user chose "Save trimmed" with a changed range.
func Show(ctx context.Context, opts Options) (r Range, ok bool, err error) {
	if opts.Duration <= 0 || opts.Size.X <= 0 || opts.Size.Y <= 0 {
		return Range{}, false, fmt.Errorf("trim: invalid video %+v", opts)
	}
	if opts.FPS <= 0 {
		opts.FPS = 30
	}
	t := ui.Call(func() *trimUI { return newTrimUI(ctx, opts) })
	t.win.Wait(ctx)
	t.player.Stop()
	return t.rng, t.saved && t.rng.Changed(), nil
}

// decodeSize is the preview resolution: the video scaled to fit 960x540,
// with even dimensions.
func decodeSize(video image.Point) image.Point {
	scale := min(1, min(960/float64(video.X), 540/float64(video.Y)))
	w, h := int(float64(video.X)*scale), int(float64(video.Y)*scale)
	return image.Pt(max(2, w-w%2), max(2, h-h%2))
}

type dragTarget int

const (
	dragNone dragTarget = iota
	dragIn
	dragOut
	dragPlayhead
)

// Timeline metrics in logical pixels.
const (
	timelineHeight = 72
	handleGrab     = 12
)

var (
	stripBg    = color.NRGBA{R: 0x2a, G: 0x2d, B: 0x33, A: 0xff}
	cutShade   = color.NRGBA{A: 0xb0}
	handleCol  = color.NRGBA{R: 0xff, G: 0xd6, B: 0x0a, A: 0xff}
	playheadCo = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
)

// trimUI is only touched on the GTK main thread, except player, whose
// methods are goroutine-safe.
type trimUI struct {
	opts   Options
	rng    Range
	player *player
	win    *ui.Window

	strip   []*cairo.Surface
	preview *gtk.Picture
	shown   *image.RGBA // frame currently in preview
	// shownPlaying is whether the play button shows Pause.
	shownPlaying bool
	playBtn      *gtk.Button
	playIcon     *gtk.Image
	status       *gtk.Label
	timeline     *gtk.DrawingArea
	saveBtn      *gtk.Button
	drag         dragTarget
	dragStart    float64
	saved        bool
}

func newTrimUI(ctx context.Context, opts Options) *trimUI {
	t := &trimUI{opts: opts, rng: NewRange(opts.Duration)}
	t.player = newPlayer(opts.Path, decodeSize(opts.Size), opts.FPS, func() { ui.Post(t.refresh) })
	t.win = ui.NewWindow(ui.WindowOptions{Title: WindowTitle, Width: 900, Height: 640, MinWidth: 560, MinHeight: 420})

	t.preview = gtk.NewPicture()
	t.preview.SetContentFit(gtk.ContentFitContain)
	t.preview.SetVExpand(true)

	t.timeline = gtk.NewDrawingArea()
	t.timeline.SetContentHeight(timelineHeight)
	t.timeline.SetMarginTop(4)
	t.timeline.SetMarginBottom(4)
	t.timeline.SetCursor(ui.Cursor("pointer"))
	t.timeline.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) { t.drawTimeline(cr, w, h) })
	drag := gtk.NewGestureDrag()
	drag.ConnectDragBegin(func(x, _ float64) { t.dragBegin(x) })
	drag.ConnectDragUpdate(func(dx, _ float64) { t.dragTo(t.dragStart + dx) })
	drag.ConnectDragEnd(func(float64, float64) { t.drag = dragNone })
	t.timeline.AddController(drag)

	box := gtk.NewBox(gtk.OrientationVertical, 0)
	ui.SetMargins(&box.Widget, 16)
	box.Append(t.preview)
	box.Append(t.transport())
	box.Append(t.timeline)
	box.Append(t.footer())
	t.win.SetChild(box)
	ui.OnKey(&t.win.Widget, true, t.handleKey)

	t.player.Show(0)
	go func() {
		frames, err := record.Filmstrip(ctx, opts.Path, opts.Duration, 14, timelineHeight)
		if err != nil {
			slog.Warn("trim filmstrip", "err", err)
		}
		ui.Post(func() {
			for _, f := range frames {
				t.strip = append(t.strip, ui.Surface(toRGBA(f)))
			}
			t.timeline.QueueDraw()
		})
	}()

	t.refresh()
	t.win.Present()
	return t
}

func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	rgba := image.NewRGBA(img.Bounds())
	draw.Draw(rgba, rgba.Rect, img, rgba.Rect.Min, draw.Src)
	return rgba
}

func (t *trimUI) transport() gtk.Widgetter {
	t.playIcon = ui.NewIcon(icons.AVPlayArrow, 24, ui.Text)
	t.playBtn = gtk.NewButton()
	t.playBtn.SetChild(t.playIcon)
	t.playBtn.AddCSSClass("circular")
	t.playBtn.AddCSSClass("suggested-action")
	t.playBtn.SetSizeRequest(40, 40)
	t.playBtn.SetFocusOnClick(false)
	t.playBtn.SetCursor(ui.Cursor("pointer"))
	t.playBtn.ConnectClicked(t.togglePlay)

	t.status = gtk.NewLabel("")
	t.status.SetMarginStart(12)

	row := gtk.NewBox(gtk.OrientationHorizontal, 0)
	row.SetMarginTop(12)
	row.SetMarginBottom(8)
	row.Append(t.playBtn)
	row.Append(t.status)
	return row
}

func (t *trimUI) footer() gtk.Widgetter {
	hint := gtk.NewLabel("Drag the yellow handles or press I / O at the playhead · Space play · ← → frame (Shift: second)")
	hint.AddCSSClass("muted")
	hint.AddCSSClass("caption")
	hint.SetXAlign(0)
	hint.SetHExpand(true)
	hint.SetWrap(true)

	cancel := gtk.NewButtonWithLabel("Cancel")
	cancel.ConnectClicked(t.win.Close)
	t.saveBtn = gtk.NewButtonWithLabel("Save trimmed")
	t.saveBtn.AddCSSClass("suggested-action")
	t.saveBtn.ConnectClicked(t.save)

	row := gtk.NewBox(gtk.OrientationHorizontal, 8)
	row.SetMarginTop(14)
	row.Append(hint)
	row.Append(cancel)
	row.Append(t.saveBtn)
	return row
}

// refresh syncs the widgets with the player and the range.
func (t *trimUI) refresh() {
	frame, pos, playing := t.player.state()
	if playing {
		t.rng.Playhead = pos
	}
	if frame != nil && frame != t.shown {
		t.shown = frame
		t.preview.SetPaintable(ui.Texture(frame))
	}
	// Swapping the icon re-measures the button, so only do it on a change.
	if playing != t.shownPlaying {
		t.shownPlaying = playing
		icon := icons.AVPlayArrow
		if playing {
			icon = icons.AVPause
		}
		t.playIcon.SetFromPaintable(ui.IconTexture(icon, 24, ui.Text))
	}
	t.status.SetText(fmt.Sprintf("%s / %s    kept %s (%s – %s)",
		clock(t.rng.Playhead), clock(t.rng.Duration), clock(t.rng.Kept()), clock(t.rng.In), clock(t.rng.Out)))
	t.saveBtn.SetSensitive(t.rng.Changed())
	t.timeline.QueueDraw()
}

func (t *trimUI) save() {
	if !t.rng.Changed() {
		return
	}
	t.saved = true
	t.win.Close()
}

func (t *trimUI) togglePlay() {
	if _, _, playing := t.player.state(); playing {
		t.player.Stop()
		t.player.Show(t.rng.Playhead)
		t.refresh()
		return
	}
	from := t.rng.Playhead
	if from >= t.rng.Out-time.Second/time.Duration(t.opts.FPS) {
		from = t.rng.In // at the end: replay the kept range
	}
	t.rng = t.rng.Seek(from)
	t.player.Play(from, t.rng.Out)
	t.refresh()
}

// seek moves the playhead (stopping playback) and shows that frame.
func (t *trimUI) seek(r Range) {
	t.rng = r
	t.player.Stop()
	t.player.Show(t.rng.Playhead)
	t.refresh()
}

// keyCommand is what a key press does in the trim window.
type keyCommand int

const (
	keyNone keyCommand = iota
	keyTogglePlay
	keyStepBack
	keyStepForward
	keySetIn
	keySetOut
	keySave
	keyCancel
)

// trimKey maps a key press to a command. Shift makes arrow steps a second
// instead of a frame.
func trimKey(k ui.Key) keyCommand {
	if !k.Plain() {
		return keyNone
	}
	switch {
	case k.Val == gdk.KEY_space:
		return keyTogglePlay
	case k.Val == gdk.KEY_Left:
		return keyStepBack
	case k.Val == gdk.KEY_Right:
		return keyStepForward
	case k.Val == gdk.KEY_i:
		return keySetIn
	case k.Val == gdk.KEY_o:
		return keySetOut
	case k.IsEnter():
		return keySave
	case k.Val == gdk.KEY_Escape:
		return keyCancel
	default:
		return keyNone
	}
}

func (t *trimUI) handleKey(k ui.Key) bool {
	step := 1
	if k.Shift() {
		step = t.opts.FPS // a second
	}
	switch trimKey(k) {
	case keyTogglePlay:
		t.togglePlay()
	case keyStepBack:
		t.seek(t.rng.Step(-step, t.opts.FPS))
	case keyStepForward:
		t.seek(t.rng.Step(step, t.opts.FPS))
	case keySetIn:
		t.seek(t.rng.SetIn(t.rng.Playhead))
	case keySetOut:
		t.seek(t.rng.SetOut(t.rng.Playhead))
	case keySave:
		t.save()
	case keyCancel:
		t.win.Close()
	default:
		return false
	}
	return true
}

func (t *trimUI) tl() timeline {
	return timeline{duration: t.rng.Duration, width: t.timeline.Width()}
}

func (t *trimUI) dragBegin(x float64) {
	t.dragStart = x
	tl, px := t.tl(), int(x)
	switch {
	case abs(px-tl.x(t.rng.In)) <= handleGrab:
		t.drag = dragIn
	case abs(px-tl.x(t.rng.Out)) <= handleGrab:
		t.drag = dragOut
	default:
		t.drag = dragPlayhead
	}
	t.dragTo(x)
}

func (t *trimUI) dragTo(x float64) {
	at := t.tl().time(int(x))
	switch t.drag {
	case dragIn:
		t.seek(t.rng.SetIn(at))
	case dragOut:
		t.seek(t.rng.SetOut(at))
	case dragPlayhead:
		t.seek(t.rng.Seek(at))
	case dragNone:
	}
}

// drawTimeline draws the filmstrip, the cut-away parts dimmed, the in and
// out handles and the playhead.
func (t *trimUI) drawTimeline(cr *cairo.Context, w, h int) {
	tl := timeline{duration: t.rng.Duration, width: w}
	r := image.Rect(0, 0, w, h)
	ui.ClipRRect(cr, r, 6)
	ui.FillRect(cr, r, stripBg)
	if n := len(t.strip); n > 0 {
		cell := float64(w) / float64(n)
		for i, img := range t.strip {
			scale := max(cell/float64(img.Width()), float64(h)/float64(img.Height()))
			x0 := float64(i) * cell
			cr.Save()
			cr.Rectangle(x0, 0, cell, float64(h))
			cr.Clip()
			cr.Translate(x0, 0)
			cr.Scale(scale, scale)
			cr.SetSourceSurface(img, 0, 0)
			cr.Paint()
			cr.Restore()
		}
	}
	inX, outX := tl.x(t.rng.In), tl.x(t.rng.Out)
	ui.FillRect(cr, image.Rect(0, 0, inX, h), cutShade)
	ui.FillRect(cr, image.Rect(outX, 0, w, h), cutShade)
	cr.Restore()

	// Kept range frame and handles.
	ui.StrokeRect(cr, image.Rect(inX, 0, outX, h), 3, handleCol)
	const hw = 10
	ui.FillRRect(cr, image.Rect(inX-hw/2, 0, inX+hw/2, h), 3, handleCol)
	ui.FillRRect(cr, image.Rect(outX-hw/2, 0, outX+hw/2, h), 3, handleCol)

	px := tl.x(t.rng.Playhead)
	ui.FillRect(cr, image.Rect(px-1, 0, px+1, h), playheadCo)
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// clock renders d as M:SS.t.
func clock(d time.Duration) string {
	tenths := int(d.Round(100*time.Millisecond) / (100 * time.Millisecond))
	return fmt.Sprintf("%d:%02d.%d", tenths/600, tenths/10%60, tenths%10)
}
