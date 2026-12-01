package trim

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"log/slog"
	"math"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/platform/record"
)

// WindowTitle identifies the trim window.
const WindowTitle = "recap-qt trim"

// Options describes the recording to trim.
type Options struct {
	Path string
	// Frames is the number of video frames; FPS their constant rate.
	Frames int
	FPS    int
	// Size is the video's pixel size (for the preview aspect ratio).
	Size image.Point
}

// Show opens the trim window and blocks until it closes. ok is true when
// the user chose "Save trimmed" with a changed range.
func Show(ctx context.Context, opts Options) (r Range, ok bool, err error) {
	if opts.Frames <= 0 || opts.FPS <= 0 || opts.Size.X <= 0 || opts.Size.Y <= 0 {
		return Range{}, false, fmt.Errorf("trim: invalid video %+v", opts)
	}
	t := ui.Call(func() *trimUI { return newTrimUI(ctx, opts) })
	t.win.Wait(ctx)
	t.player.Close()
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

// Window and timeline metrics in logical pixels.
const (
	windowWidth  = 1040
	windowMargin = kit.S4
	// rulerHeight is the seconds ruler above the filmstrip; trackHeight
	// the filmstrip itself.
	rulerHeight = 18
	trackHeight = 64
	// handleWidth is the grip drawn outside each end of the kept range;
	// the track is inset by it so the handles stay visible at the ends.
	handleWidth = 14
	handleGrab  = handleWidth
	stageMargin = kit.S6
)

// filmstripTiles is how many thumbnails fill a timeline width pixels wide
// with uncropped frames of the video's aspect ratio.
func filmstripTiles(video image.Point, width int) int {
	tileW := float64(trackHeight) * float64(video.X) / float64(video.Y)
	return max(1, int(math.Ceil(float64(width)/tileW)))
}

// trimUI is only touched on the main thread, except player, whose methods
// are goroutine-safe.
type trimUI struct {
	opts   Options
	rng    Range
	player *player
	win    *ui.Window

	strip []*qt.QImage
	// shown is the frame on the stage and shownImg its Qt copy.
	shown    *image.RGBA
	shownImg *qt.QImage
	// shownPlaying is whether the play button shows Pause.
	shownPlaying bool

	stage    *qt.QWidget
	badge    *qt.QLabel
	playBtn  *qt.QToolButton
	timecode *qt.QLabel
	inBtn    *qt.QPushButton
	outBtn   *qt.QPushButton
	kept     *qt.QLabel
	timeline *qt.QWidget
	bar      *kit.ActionBar
	drag     dragTarget
	saved    bool
}

func newTrimUI(ctx context.Context, opts Options) *trimUI {
	t := &trimUI{opts: opts, rng: NewRange(opts.Frames, opts.FPS)}
	t.win = ui.NewWindow(ui.WindowOptions{Title: WindowTitle, Width: windowWidth, Height: 700, MinWidth: 640, MinHeight: 480})
	// The player's decoders outlive the window, so their refreshes are
	// dropped once it has closed.
	t.player = newPlayer(opts.Path, decodeSize(opts.Size), opts.FPS, func() { t.win.Post(t.refresh) })

	t.stage = kit.NewStage(t.paintFrame)
	sl := qt.NewQVBoxLayout(t.stage)
	sl.SetContentsMargins(0, 0, 0, kit.S3)
	sl.AddStretch()
	t.badge = kit.Badge("")
	sl.AddWidget3(t.badge.QWidget, 0, qt.AlignHCenter)

	t.timeline = t.newTimeline()
	tw := qt.NewQWidget2()
	tl := qt.NewQVBoxLayout(tw)
	tl.SetContentsMargins(windowMargin, 0, windowMargin, windowMargin)
	tl.AddWidget(t.timeline)

	t.bar = kit.NewActionBar("Cancel", "Save trimmed")
	t.bar.AddStatus(kit.Hint("Play", "Space"))
	t.bar.AddStatus(kit.Hint("Set in / out", "I", "O"))
	t.bar.AddStatus(kit.Hint("Frame", "←", "→"))
	t.bar.AddStatus(kit.Hint("Second", "Shift"))
	t.bar.Cancel.OnClicked(func() { t.win.Close() })
	t.bar.Primary.OnClicked(t.save)

	root := qt.NewQVBoxLayout(t.win.QWidget)
	root.SetContentsMargins(0, 0, 0, 0)
	root.SetSpacing(0)
	root.AddWidget2(t.stage, 1)
	root.AddWidget(t.transport())
	root.AddWidget(tw)
	root.AddWidget(t.bar.QWidget)

	// Capture keys before the buttons do, so Space always plays.
	t.win.OnClose(ui.OnKeyCapture(t.win.QWidget, t.handleKey))

	t.player.Show(0)
	go func() {
		tiles := filmstripTiles(opts.Size, windowWidth-2*windowMargin-2*handleWidth)
		frames, err := record.Filmstrip(ctx, opts.Path, t.rng.FrameTime(opts.Frames), tiles, trackHeight)
		if err != nil {
			slog.Warn("trim filmstrip", "err", err)
		}
		t.win.Post(func() {
			for _, f := range frames {
				t.strip = append(t.strip, ui.QImage(toRGBA(f)))
			}
			t.timeline.Update()
		})
	}()

	t.refresh()
	t.win.Show()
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

// transport is the row under the stage: step back, play, step forward,
// the timecode, and the In, Out and Kept readouts.
func (t *trimUI) transport() *qt.QWidget {
	row := qt.NewQWidget2()
	l := qt.NewQHBoxLayout(row)
	l.SetContentsMargins(windowMargin, kit.S3, windowMargin, kit.S2)
	l.SetSpacing(kit.S2)
	fg := ui.Colors().Fg

	step := func(icon []byte, tip string, n int) *qt.QToolButton {
		b := qt.NewQToolButton2()
		kit.Name(b.QObject, "kitTool")
		b.SetIcon(ui.Icon(icon, 18, fg))
		b.SetToolTip(tip)
		b.SetFixedSize2(32, 32)
		b.SetFocusPolicy(qt.NoFocus)
		b.OnClicked(func() { t.seek(t.rng.Step(n)) })
		return b
	}
	t.playBtn = qt.NewQToolButton2()
	kit.Name(t.playBtn.QObject, "kitPlay")
	t.playBtn.SetFixedSize2(34, 34)
	t.playBtn.SetToolTip("Play (Space)")
	t.playBtn.SetFocusPolicy(qt.NoFocus)
	t.playBtn.OnClicked(t.togglePlay)
	t.setPlayIcon(false)

	t.timecode = qt.NewQLabel2()
	kit.Name(t.timecode.QObject, "kitMono")
	t.inBtn = qt.NewQPushButton2()
	kit.Name(t.inBtn.QObject, "kitIO")
	t.inBtn.SetToolTip("Go to the first kept frame (set it with I)")
	t.inBtn.SetFocusPolicy(qt.NoFocus)
	t.inBtn.OnClicked(func() { t.seek(t.rng.Seek(t.rng.In)) })
	t.outBtn = qt.NewQPushButton2()
	kit.Name(t.outBtn.QObject, "kitIO")
	t.outBtn.SetToolTip("Go to the last kept frame (set it with O)")
	t.outBtn.SetFocusPolicy(qt.NoFocus)
	t.outBtn.OnClicked(func() { t.seek(t.rng.Seek(t.rng.Out)) })
	t.kept = qt.NewQLabel2()
	kit.Name(t.kept.QObject, "kitReadout")

	l.AddWidget(step(icons.AVSkipPrevious, "Previous frame (←)", -1).QWidget)
	l.AddWidget(t.playBtn.QWidget)
	l.AddWidget(step(icons.AVSkipNext, "Next frame (→)", 1).QWidget)
	l.AddSpacing(kit.S2)
	l.AddWidget(t.timecode.QWidget)
	l.AddStretch()
	l.AddWidget(t.inBtn.QWidget)
	l.AddWidget(t.outBtn.QWidget)
	l.AddSpacing(kit.S2)
	l.AddWidget(t.kept.QWidget)
	return row
}

func (t *trimUI) setPlayIcon(playing bool) {
	icon := icons.AVPlayArrow
	if playing {
		icon = icons.AVPause
	}
	t.playBtn.SetIcon(ui.Icon(icon, 20, ui.Colors().AccentFg))
	t.playBtn.SetIconSize(qt.NewQSize2(20, 20))
}

// paintFrame draws the current frame fitted into the stage.
func (t *trimUI) paintFrame(p *qt.QPainter, size image.Point) {
	if t.shownImg == nil {
		return
	}
	area := image.Rect(stageMargin, stageMargin, size.X-stageMargin, size.Y-stageMargin-kit.S6)
	dst := fit(t.opts.Size, area)
	if dst.Empty() {
		return
	}
	p.SetRenderHint(qt.QPainter__SmoothPixmapTransform)
	ui.ClipRRect(p, dst, kit.RadiusMd)
	p.DrawImage6(ui.QRect(dst), t.shownImg)
	p.Restore()
}

// fit is the largest rectangle of the aspect of size centred in area.
func fit(size image.Point, area image.Rectangle) image.Rectangle {
	if size.X <= 0 || size.Y <= 0 || area.Empty() {
		return image.Rectangle{}
	}
	scale := min(float64(area.Dx())/float64(size.X), float64(area.Dy())/float64(size.Y))
	w, h := int(float64(size.X)*scale), int(float64(size.Y)*scale)
	x, y := area.Min.X+(area.Dx()-w)/2, area.Min.Y+(area.Dy()-h)/2
	return image.Rect(x, y, x+w, y+h)
}

// refresh syncs the widgets with the player and the range.
func (t *trimUI) refresh() {
	frame, pos, playing := t.player.state()
	if playing {
		t.rng.Playhead = pos
	}
	if frame != nil && frame != t.shown {
		t.shown = frame
		t.shownImg = ui.QImage(frame)
		t.stage.Update()
	}
	if playing != t.shownPlaying {
		t.shownPlaying = playing
		t.setPlayIcon(playing)
	}
	r := t.rng
	t.badge.SetText(fmt.Sprintf("Frame %d of %d", r.Playhead+1, r.Frames))
	t.timecode.SetText(fmt.Sprintf("%s / %s", clock(r.FrameTime(r.Playhead)), clock(r.FrameTime(r.Frames))))
	t.inBtn.SetText("In " + clock(r.FrameTime(r.In)))
	t.outBtn.SetText("Out " + clock(r.FrameTime(r.Out+1)))
	t.kept.SetText(fmt.Sprintf("Kept %.2f s · %d frames", r.KeptTime().Seconds(), r.Kept()))
	t.bar.Primary.SetEnabled(r.Changed())
	t.timeline.Update()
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
	t.rng = t.rng.Seek(t.rng.Playhead)
	t.player.Loop(t.rng.In, t.rng.Out, t.rng.Playhead)
	t.refresh()
}

// seek moves the playhead (stopping playback) and shows that frame.
func (t *trimUI) seek(r Range) {
	t.rng = r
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
	case k.Code == qt.Key_Space:
		return keyTogglePlay
	case k.Code == qt.Key_Left:
		return keyStepBack
	case k.Code == qt.Key_Right:
		return keyStepForward
	case k.Code == qt.Key_I:
		return keySetIn
	case k.Code == qt.Key_O:
		return keySetOut
	case k.IsEnter():
		return keySave
	case k.Code == qt.Key_Escape:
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
		t.seek(t.rng.Step(-step))
	case keyStepForward:
		t.seek(t.rng.Step(step))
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

// newTimeline builds the ruler, filmstrip, handles and playhead widget.
func (t *trimUI) newTimeline() *qt.QWidget {
	w := qt.NewQWidget2()
	w.SetFixedHeight(rulerHeight + trackHeight + 6)
	w.SetMouseTracking(true)
	w.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p := ui.NewPainter(w)
		defer p.End()
		t.paintTimeline(p, w.Width())
	})
	w.OnMousePressEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if ev.Button() != qt.LeftButton {
			return
		}
		x := ev.Position().X() - handleWidth
		t.drag = handleAt(t.tl(), t.rng, int(x))
		t.dragTo(x)
	})
	w.OnMouseMoveEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		x := ev.Position().X() - handleWidth
		if t.drag != dragNone {
			t.dragTo(x)
			return
		}
		shape := qt.PointingHandCursor
		if h := handleAt(t.tl(), t.rng, int(x)); h == dragIn || h == dragOut {
			shape = qt.SizeHorCursor
		}
		ui.SetCursor(w, shape)
	})
	w.OnMouseReleaseEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) { t.drag = dragNone })
	return w
}

// tl maps frames to x on the track, which is inset by the handle width.
func (t *trimUI) tl() timeline {
	return timeline{frames: t.rng.Frames, width: t.timeline.Width() - 2*handleWidth}
}

// handleAt picks what a drag starting at x (on the track) moves: the
// nearer handle within reach, else the playhead.
func handleAt(tl timeline, r Range, x int) dragTarget {
	dIn, dOut := abs(x-tl.x(r.In)), abs(x-tl.x(r.Out+1))
	switch {
	case dIn <= handleGrab && (dIn < dOut || (dIn == dOut && x <= tl.x(r.In))):
		return dragIn
	case dOut <= handleGrab:
		return dragOut
	default:
		return dragPlayhead
	}
}

// dragTo moves the dragged handle to the frame boundary nearest x (the
// playhead to the frame under x) and shows that exact frame.
func (t *trimUI) dragTo(x float64) {
	tl := t.tl()
	next := t.rng
	switch t.drag {
	case dragIn:
		next = t.rng.SetIn(tl.boundary(x))
	case dragOut:
		next = t.rng.SetOut(tl.boundary(x) - 1)
	case dragPlayhead:
		next = t.rng.Seek(tl.frame(x))
	case dragNone:
		return
	}
	if next == t.rng && t.drag != dragPlayhead {
		return // still on the same frame: nothing to decode
	}
	t.seek(next)
}

// paintTimeline draws the seconds ruler, the filmstrip with the cut-away
// parts shaded, the accent handles outside the kept range and the
// playhead.
func (t *trimUI) paintTimeline(p *qt.QPainter, width int) {
	pal := ui.Colors()
	tl := timeline{frames: t.rng.Frames, width: width - 2*handleWidth}
	ox, top := handleWidth, rulerHeight
	track := image.Rect(ox, top, ox+tl.width, top+trackHeight)
	t.paintRuler(p, tl, ox)

	ui.ClipRRect(p, track, kit.RadiusSm)
	ui.FillRect(p, track, pal.Base)
	t.paintFilmstrip(p, track)
	inX, outX := ox+tl.x(t.rng.In), ox+tl.x(t.rng.Out+1)
	shade := ui.WithAlpha(pal.Bg, 0.72)
	ui.FillRect(p, image.Rect(track.Min.X, top, inX, track.Max.Y), shade)
	ui.FillRect(p, image.Rect(outX, top, track.Max.X, track.Max.Y), shade)
	p.Restore()

	// The kept range: accent outline top and bottom, grips outside it.
	ui.FillRect(p, image.Rect(inX, top-2, outX, top), pal.Accent)
	ui.FillRect(p, image.Rect(inX, track.Max.Y, outX, track.Max.Y+2), pal.Accent)
	t.paintHandle(p, image.Rect(inX-handleWidth, top-2, inX, track.Max.Y+2), pal)
	t.paintHandle(p, image.Rect(outX, top-2, outX+handleWidth, track.Max.Y+2), pal)

	// The playhead sits in the middle of its frame, with a marker on top.
	px := ox + (tl.x(t.rng.Playhead)+tl.x(t.rng.Playhead+1))/2
	ui.FillRect(p, image.Rect(px-1, top-8, px+1, track.Max.Y+4), pal.Fg)
	marker := qt.NewQPainterPath()
	defer marker.Delete()
	marker.MoveTo2(float64(px)-6, float64(top)-12)
	marker.LineTo2(float64(px)+6, float64(top)-12)
	marker.LineTo2(float64(px)+6, float64(top)-7)
	marker.LineTo2(float64(px), float64(top)-2)
	marker.LineTo2(float64(px)-6, float64(top)-7)
	marker.CloseSubpath()
	brush := qt.NewQBrush3(ui.QColor(pal.Fg))
	defer brush.Delete()
	p.FillPath(marker, brush)
}

// paintHandle draws one grip with two lines down its middle.
func (t *trimUI) paintHandle(p *qt.QPainter, r image.Rectangle, pal ui.Palette) {
	ui.FillRRect(p, r, 4, pal.Accent)
	cx, cy := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
	grip := ui.WithAlpha(pal.AccentFg, 0.85)
	ui.FillRect(p, image.Rect(cx-3, cy-9, cx-1, cy+9), grip)
	ui.FillRect(p, image.Rect(cx+1, cy-9, cx+3, cy+9), grip)
}

// paintRuler draws a tick per step and a label per labelled step, spaced
// so labels stay at least 48px apart.
func (t *trimUI) paintRuler(p *qt.QPainter, tl timeline, ox int) {
	pal := ui.Colors()
	total := t.rng.FrameTime(t.rng.Frames).Seconds()
	if total <= 0 || tl.width <= 0 {
		return
	}
	pxPerSec := float64(tl.width) / total
	step := rulerStep(pxPerSec)
	p.SetFont(ui.Font(10, false))
	p.SetPen(ui.QColor(ui.WithAlpha(pal.Fg, 0.45)))
	tick := ui.WithAlpha(pal.Fg, 0.25)
	for s := 0.0; s <= total+1e-9; s += step / 2 {
		x := ox + int(s*pxPerSec)
		major := math.Mod(s, step) < 1e-9
		h := 4
		if major {
			h = 7
			p.DrawText7(x-24, 0, 48, rulerHeight-7, int(qt.AlignHCenter|qt.AlignBottom), fmt.Sprintf("%gs", s))
		}
		ui.FillRect(p, image.Rect(x, rulerHeight-h-2, x+1, rulerHeight-2), tick)
	}
}

// rulerStep is the labelled interval in seconds for a ruler with
// pxPerSec pixels per second.
func rulerStep(pxPerSec float64) float64 {
	for _, s := range []float64{1, 2, 5, 10, 15, 30, 60, 120, 300, 600} {
		if s*pxPerSec >= 48 {
			return s
		}
	}
	return 1200
}

// paintFilmstrip lays the thumbnails side by side, each scaled to cover its
// cell and centred in it, so a cell of the frame's aspect shows it whole.
func (t *trimUI) paintFilmstrip(p *qt.QPainter, track image.Rectangle) {
	n := len(t.strip)
	if n == 0 {
		return
	}
	cell := float64(track.Dx()) / float64(n)
	divider := color.NRGBA{A: 0x50}
	for i, img := range t.strip {
		iw, ih := float64(img.Width()), float64(img.Height())
		scale := max(cell/iw, float64(track.Dy())/ih)
		x0 := float64(track.Min.X) + float64(i)*cell
		dw, dh := iw*scale, ih*scale
		p.Save()
		clip := qt.NewQRectF4(x0, float64(track.Min.Y), cell, float64(track.Dy()))
		dst := qt.NewQRectF4(x0+(cell-dw)/2, float64(track.Min.Y)+(float64(track.Dy())-dh)/2, dw, dh)
		p.SetClipRect(clip)
		p.DrawImage5(dst, img)
		clip.Delete()
		dst.Delete()
		p.Restore()
		if i > 0 {
			ui.FillRect(p, image.Rect(int(x0), track.Min.Y, int(x0)+1, track.Max.Y), divider)
		}
	}
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// clock renders d as M:SS.mmm.
func clock(d time.Duration) string {
	ms := int(d.Round(time.Millisecond) / time.Millisecond)
	return fmt.Sprintf("%d:%02d.%03d", ms/60000, ms/1000%60, ms%1000)
}
