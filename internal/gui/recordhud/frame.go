package recordhud

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"math"
	"sync"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"

	"github.com/Oppossome/goshot/internal/platform/placement"
)

// Frame layout in dp.
const (
	frameThicknessDp = 3
	frameGapDp       = 8 // between the frame and the bar
)

// arrangement places the recording windows around the recorded area, all
// in the same units (dp in compositor coordinates).
type arrangement struct {
	// bar is the bar's top-left corner when barBeside is set; otherwise
	// there is no room outside the area and the bar keeps its default spot.
	bar       image.Point
	barBeside bool
	// frame holds the edges that fit on screen, outside the area. An edge
	// would be recorded inside the area, so edges that do not fit are left
	// out.
	frame []image.Rectangle
}

// arrange puts a frame of frameThicknessDp around area and the bar (of size
// bar) centred below it, or above it when there is no room below. Nothing
// is placed over area, since that would be recorded.
func arrange(area, screen image.Rectangle, bar image.Point) arrangement {
	var a arrangement
	if area.Empty() {
		return a
	}
	outer := area.Inset(-frameThicknessDp)
	edges := []image.Rectangle{
		image.Rect(outer.Min.X, outer.Min.Y, outer.Max.X, area.Min.Y), // top
		image.Rect(outer.Min.X, area.Max.Y, outer.Max.X, outer.Max.Y), // bottom
		image.Rect(outer.Min.X, area.Min.Y, area.Min.X, area.Max.Y),   // left
		image.Rect(area.Max.X, area.Min.Y, outer.Max.X, area.Max.Y),   // right
	}
	for _, e := range edges {
		if e = e.Intersect(screen); !e.Empty() {
			a.frame = append(a.frame, e)
		}
	}

	x := area.Min.X + (area.Dx()-bar.X)/2
	x = max(screen.Min.X, min(x, screen.Max.X-bar.X))
	if below := outer.Max.Y + frameGapDp; below+bar.Y <= screen.Max.Y {
		a.bar, a.barBeside = image.Pt(x, below), true
	} else if above := outer.Min.Y - frameGapDp - bar.Y; above >= screen.Min.Y {
		a.bar, a.barBeside = image.Pt(x, above), true
	}
	return a
}

// toDp converts a rectangle in pixels to dp, rounding outward so the
// result covers every pixel of r.
func toDp(r image.Rectangle, scale float32) image.Rectangle {
	s := float64(scale)
	return image.Rect(
		int(math.Floor(float64(r.Min.X)/s)), int(math.Floor(float64(r.Min.Y)/s)),
		int(math.Ceil(float64(r.Max.X)/s)), int(math.Ceil(float64(r.Max.Y)/s)),
	)
}

// toPx converts a point in dp to pixels.
func toPx(p image.Point, scale float32) image.Point {
	return image.Pt(int(math.Round(float64(float32(p.X)*scale))), int(math.Round(float64(float32(p.Y)*scale))))
}

// frame is the set of edge windows drawn around the recorded area.
type frame struct {
	wg      sync.WaitGroup
	mu      sync.Mutex
	colour  color.NRGBA
	windows []*app.Window
}

// open shows one window per edge (in dp) and returns at once; the windows
// close when ctx is cancelled.
func (f *frame) open(ctx context.Context, edges []image.Rectangle, scale float32) {
	for side, r := range edges {
		w := new(app.Window)
		f.mu.Lock()
		f.windows = append(f.windows, w)
		f.mu.Unlock()
		f.wg.Go(func() {
			if err := f.showEdge(ctx, w, side, r, scale); err != nil {
				slog.Warn("recording frame", "err", err)
			}
		})
	}
}

// setColour recolours the frame, redrawing it if the colour changed.
func (f *frame) setColour(c color.NRGBA) {
	f.mu.Lock()
	changed := f.colour != c
	f.colour = c
	windows := f.windows
	f.mu.Unlock()
	if !changed {
		return
	}
	for _, w := range windows {
		w.Invalidate()
	}
}

func (f *frame) currentColour() color.NRGBA {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.colour
}

// wait blocks until every edge window has closed.
func (f *frame) wait() { f.wg.Wait() }

func (f *frame) showEdge(ctx context.Context, w *app.Window, side int, r image.Rectangle, scale float32) error {
	size := r.Size()
	w.Option(
		app.Title(placement.RecordingPartTitle(placement.RecordingFrame(side), r.Min)),
		app.Size(unit.Dp(size.X), unit.Dp(size.Y)),
		app.MinSize(unit.Dp(size.X), unit.Dp(size.Y)),
		app.MaxSize(unit.Dp(size.X), unit.Dp(size.Y)),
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
	)
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if e.Err != nil {
				return fmt.Errorf("frame edge %d: %w", side, e.Err)
			}
			return nil
		case app.ViewEvent:
			view = e
		case app.FrameEvent:
			if view != nil && view.Valid() && !placed {
				placed = true
				placeAt(view, toPx(r.Min, scale), "recording frame")
			}
			ops.Reset()
			paint.FillShape(&ops, f.currentColour(), clip.Rect{Max: e.Size}.Op())
			e.Frame(&ops)
			if ctx.Err() != nil && !closing {
				closing = true
				w.Perform(system.ActionClose)
			}
		}
	}
}

// placeAt moves a window's top-left corner to p (pixels). Where only the
// KWin script can move windows, the window title has done it already.
func placeAt(view app.ViewEvent, p image.Point, what string) {
	err := placement.Place(view, placement.At(p))
	if err != nil && !errors.Is(err, placement.ErrCompositorPlaced) {
		slog.Warn("could not position the "+what, "err", err)
	}
}
