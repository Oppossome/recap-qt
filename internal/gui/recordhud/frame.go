package recordhud

import (
	"errors"
	"image"
	"image/color"
	"log/slog"
	"math"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/platform/placement"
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

// snapSlackPx is the gap, in pixels, kept between the recorded area and
// the frame. Under fractional scaling the compositor snaps each surface's
// position and size to whole pixels, which can grow an edge by a pixel
// into the area; the gap absorbs that so the frame is never recorded.
const snapSlackPx = 1

// frameArea is the area the frame surrounds, in dp: the recorded area (in
// pixels) grown by snapSlackPx and rounded outward.
func frameArea(area image.Rectangle, scale float32) image.Rectangle {
	return toDp(area.Inset(-snapSlackPx), scale)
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

// frame is the set of edge windows drawn around the recorded area. It is
// only touched on the main thread.
type frame struct {
	colour  color.NRGBA
	windows []*ui.Window
}

// overlayFlags keep recap-qt's recording windows above others, out of the
// task bar and without a frame.
const overlayFlags = qt.Tool | qt.WindowStaysOnTopHint | qt.FramelessWindowHint

// open shows one window per edge. edges are in compositor units; scale
// converts them to pixels where windows are placed in pixels (X11).
func (f *frame) open(edges []image.Rectangle, scale float32) {
	for side, r := range edges {
		size := r.Size()
		w := ui.NewWindow(ui.WindowOptions{
			Title:       placement.RecordingPartTitle(placement.RecordingFrame(side), r.Min),
			Width:       size.X,
			Height:      size.Y,
			Undecorated: true,
			Fixed:       true,
		})
		// The frame never takes clicks: the user works inside the area.
		w.SetWindowFlags(w.WindowFlags() | overlayFlags | qt.WindowTransparentForInput)
		w.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
			p := ui.NewPainter(w.QWidget)
			defer p.End()
			ui.FillRect(p, image.Rect(0, 0, w.Width(), w.Height()), f.colour)
		})
		placeWindow(w, r.Min, toPx(r.Min, scale), "recording frame")
		f.windows = append(f.windows, w)
		w.Show()
	}
}

// setColour recolours the frame, repainting it if the colour changed.
func (f *frame) setColour(c color.NRGBA) {
	if f.colour == c {
		return
	}
	f.colour = c
	for _, w := range f.windows {
		w.Update()
	}
}

// close closes every edge window.
func (f *frame) close() {
	for _, w := range f.windows {
		w.Close()
	}
	f.windows = nil
}

// pinnedLayer is the layer surface for a window placed at exact output
// coordinates. ExclusiveZone -1 makes its margins count from the output's
// edge; otherwise the compositor offsets them by the panels' reserved
// space, and the frame and bar land below a top panel (or beside a left
// one) instead of around the area.
var pinnedLayer = ui.LayerOptions{Namespace: "recap-qt-recording", ExclusiveZone: -1}

// placeWindow puts a window's top-left corner at units (compositor
// coordinates) on layer-shell desktops, or at px (pixels) once it is shown
// elsewhere. Where only the KWin script can move windows, the window title
// does it.
//
//nolint:unparam // units reaches the layer shell, which exists only on Linux.
func placeWindow(w *ui.Window, units, px image.Point, what string) {
	if ui.LayerShellSupported() {
		ui.MakeLayer(w.QWidget, pinnedLayer)
		ui.PlaceLayerAt(w.QWidget, units)
		return
	}
	w.OnShown(func() {
		err := placement.Place(ui.NativeHandle(w.QWidget), placement.At(px))
		if err != nil && !errors.Is(err, placement.ErrCompositorPlaced) {
			slog.Warn("could not position the "+what, "err", err)
		}
	})
}
