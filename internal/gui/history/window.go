// Package history is the History overlay: a sheet pulled up from the
// bottom of the screen with the most recent captures, from which they can
// be copied, saved, edited, trimmed, converted to GIF, dragged out or
// forgotten. The captures themselves live in internal/history.
package history

import (
	"context"
	"errors"
	"image"
	"image/color"
	"log/slog"
	"path/filepath"
	"slices"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	hist "github.com/Oppossome/recap-qt/internal/history"
)

// WindowTitle identifies the overlay.
const WindowTitle = "recap-qt history"

// Actions performs what needs the platform or the app; the overlay works
// on the store directly for everything else. Every function runs off the
// main thread.
type Actions struct {
	// Copy puts the entry on the clipboard and marks it copied.
	Copy func(ctx context.Context, e hist.Entry) error
	// Save writes the entry to the screenshot folder and returns the path.
	Save func(e hist.Entry) (string, error)
	// Reveal shows a saved file in the file manager.
	Reveal func(path string) error
	// DragFile writes an unsaved entry to a file with a friendly name for
	// dragging out.
	DragFile func(e hist.Entry) (string, error)
	// ConvertGIF converts an MP4 recording in place. It keeps running if
	// the overlay closes, and marks the entry busy in the store meanwhile.
	ConvertGIF func(ctx context.Context, e hist.Entry) error
}

// Outcome is how the overlay closed.
type Outcome int

// Overlay outcomes.
const (
	// Closed means dismissed, or done after a copy or a drop.
	Closed Outcome = iota
	// Edit means the user chose Edit… on an image entry.
	Edit
	// Trim means the user chose Trim… on a recording entry.
	Trim
)

// Result is how the overlay closed and, for Edit and Trim, on which entry.
type Result struct {
	Outcome Outcome
	Entry   hist.Entry
}

// ErrAlreadyOpen means the overlay is already showing.
var ErrAlreadyOpen = errors.New("history is already open")

// current is the open overlay, if any. Main thread only.
var current *overlay

// Show opens the overlay over the screen the pointer is on and blocks
// until it closes. It must not be called on the main thread.
func Show(ctx context.Context, store *hist.Store, actions Actions) (Result, error) {
	o := ui.Call(func() *overlay {
		if current != nil {
			return nil
		}
		current = newOverlay(ctx, store, actions)
		return current
	})
	if o == nil {
		return Result{}, ErrAlreadyOpen
	}
	o.win.Wait(ctx)
	return o.outcome, nil
}

// Close puts the overlay away; it reports whether it was open. It may be
// called from any goroutine except the main thread.
func Close() bool {
	return ui.Call(func() bool {
		if current == nil {
			return false
		}
		current.finish(Result{})
		return true
	})
}

// Hide closes the overlay at once, without sliding, for a capture that is
// about to start. It reports whether the overlay was open; the caller then
// waits ui.HideSettle before grabbing the screen. It must not be called on
// the main thread.
func Hide() bool {
	return ui.Call(func() bool {
		if current == nil {
			return false
		}
		current.closing = true
		current.win.Close()
		return true
	})
}

// Layout, in logical pixels.
const (
	sheetMaxWidth = 860
	sheetMargin   = 16 // around the sheet: its gap to the screen edges
	sheetTopGap   = 64 // the sheet never comes closer to the top
	sheetPad      = 20 // inside the sheet, left and right of the grid
	gridGap       = 12
	peekDp        = 60 // how much of the sheet shows while dragging out
	animMs        = 260
	tickMs        = 16
	scrimAlpha    = 0.42
)

// sheetState is where the sheet is heading.
type sheetState int

const (
	stateHidden sheetState = iota // below the screen
	stateOpen
	statePeek // only the header shows, while dragging out
)

// overlay is only touched on the main thread.
type overlay struct {
	ctx     context.Context
	store   *hist.Store
	actions Actions

	win         *ui.Window
	sheet       *qt.QFrame
	grip        *qt.QWidget
	header      *qt.QWidget
	count       *qt.QLabel
	filter      *kit.Segmented
	confirm     *qt.QWidget
	confirmText *qt.QLabel
	body        *qt.QScrollArea
	footer      *qt.QWidget
	result      *resultLine
	menu        *kit.Menu

	entries   []hist.Entry // shown, in order
	total     int          // entries in the store, before the filter
	tiles     []*tile
	tileWidth int                   // the tiles' width when they were made
	thumbs    map[string]*qt.QImage // by thumbnail path
	selected  string                // entry id
	shown     filter
	acting    bool // an action runs; one at a time

	// The sheet's slide: y is its top edge, scrim the scrim's opacity
	// (0–1); both move towards state's targets.
	state       sheetState
	y           int
	scrim       float64
	fromY       int
	fromScrim   float64
	animStart   time.Time
	stopAnim    func()
	afterAnim   func()
	dragging    bool
	closing     bool
	outcome     Result
	unsubscribe func()
	removeKeys  func()
}

func newOverlay(ctx context.Context, store *hist.Store, actions Actions) *overlay {
	o := &overlay{ctx: ctx, store: store, actions: actions, thumbs: map[string]*qt.QImage{}, shown: filterAll}
	o.win = ui.NewWindow(ui.WindowOptions{Title: WindowTitle, Undecorated: true})
	o.win.SetWindowFlags(o.win.WindowFlags() | qt.Tool | qt.WindowStaysOnTopHint)
	o.win.SetAttribute(qt.WA_TranslucentBackground)
	o.win.SetFocusPolicy(qt.StrongFocus)
	o.win.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p := ui.NewPainter(o.win.QWidget)
		defer p.End()
		ui.FillRect(p, image.Rect(0, 0, o.win.Width(), o.win.Height()), color.NRGBA{A: uint8(255 * o.scrim * scrimAlpha)})
	})
	o.win.OnResizeEvent(func(super func(*qt.QResizeEvent), ev *qt.QResizeEvent) {
		super(ev)
		o.layout()
	})
	// A press on the scrim puts the overlay away.
	o.win.OnMousePressEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		pos := ev.Position()
		if !image.Pt(int(pos.X()), int(pos.Y())).In(o.sheetRect()) {
			o.finish(Result{})
		}
	})
	o.build()
	o.removeKeys = ui.OnKeyCapture(o.win.QWidget, o.handleKey)
	o.unsubscribe = store.Subscribe(func() { o.win.Post(o.reload) })
	o.win.Every(50, o.tickBusy)
	o.win.OnClose(o.closed)

	o.reload()
	if es := o.entries; len(es) > 0 {
		o.selected = es[0].ID
		o.syncTiles()
	}
	o.place()
	return o
}

// place shows the window over the whole output the pointer is on.
func (o *overlay) place() {
	if ui.LayerShellSupported() {
		ui.MakeLayer(o.win.QWidget, ui.LayerOptions{
			Namespace:     "recap-qt-history",
			Anchor:        ui.AllEdges,
			Keyboard:      ui.KeyboardExclusive,
			ExclusiveZone: -1,
		})
	} else if m, ok := ui.MonitorAt(pointer()); ok {
		o.win.SetGeometry(m.Bounds.Min.X, m.Bounds.Min.Y, m.Bounds.Dx(), m.Bounds.Dy())
	}
	o.win.OnShown(func() {
		o.layout()
		o.animate(stateOpen, nil)
	})
	o.win.Show()
	o.win.ActivateWindow()
	o.win.SetFocus()
}

func pointer() image.Point {
	p := qt.QCursor_Pos()
	return image.Pt(p.X(), p.Y())
}

// build creates the sheet: grip, header, the Clear confirmation, the grid
// and the footer.
func (o *overlay) build() {
	o.sheet = qt.NewQFrame(o.win.QWidget)
	kit.Name(o.sheet.QObject, "kitSheet")
	col := qt.NewQVBoxLayout(o.sheet.QWidget)
	col.SetContentsMargins(0, 0, 0, 0)
	col.SetSpacing(0)

	o.grip = qt.NewQWidget2()
	o.grip.SetFixedHeight(14)
	o.grip.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p := ui.NewPainter(o.grip)
		defer p.End()
		x := o.grip.Width()/2 - 18
		ui.FillRRect(p, image.Rect(x, 8, x+36, 12), 2, ui.WithAlpha(ui.Colors().Fg, 0.18))
	})
	col.AddWidget(o.grip)
	col.AddWidget(o.buildHeader())
	col.AddWidget(o.buildConfirm())

	o.body = qt.NewQScrollArea2()
	o.body.SetWidgetResizable(true)
	o.body.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	o.body.SetFrameShape(qt.QFrame__NoFrame)
	o.body.SetFocusPolicy(qt.NoFocus)
	o.body.SetStyleSheet("QScrollArea, QScrollArea > QWidget > QWidget { background: transparent; }")
	col.AddWidget(o.body.QWidget)
	col.AddWidget(o.buildFooter())

	o.menu = kit.NewMenu(o.win.QWidget)
}

func (o *overlay) buildHeader() *qt.QWidget {
	o.header = qt.NewQWidget2()
	row := qt.NewQHBoxLayout(o.header)
	row.SetContentsMargins(sheetPad, kit.S1, kit.S3, kit.S3)
	row.SetSpacing(kit.S3)
	title := qt.NewQLabel3("History")
	kit.Name(title.QObject, "kitTitle")
	o.count = qt.NewQLabel2()
	kit.Name(o.count.QObject, "kitValue")
	o.count.SetSizePolicy2(qt.QSizePolicy__Fixed, qt.QSizePolicy__Fixed)
	o.filter = kit.NewSegmented([]kit.Option{
		{Value: string(filterAll), Label: "All"},
		{Value: string(filterImages), Label: "Screenshots"},
		{Value: string(filterVideos), Label: "Recordings"},
	}, string(filterAll))
	o.filter.OnChange(func(v string) {
		o.shown = filter(v)
		o.reload()
	})
	clear := headerTool(icons.ActionDelete, "Clear history")
	clear.OnClicked(o.askClear)
	closeBtn := headerTool(icons.NavigationClose, "Close (Esc)")
	closeBtn.OnClicked(func() { o.finish(Result{}) })
	row.AddWidget(title.QWidget)
	row.AddWidget(o.count.QWidget)
	row.AddStretch()
	row.AddWidget(o.filter.QWidget)
	row.AddWidget(clear.QWidget)
	row.AddWidget(closeBtn.QWidget)
	return o.header
}

func headerTool(icon []byte, tip string) *qt.QToolButton {
	b := qt.NewQToolButton2()
	kit.Name(b.QObject, "kitTool")
	b.SetIcon(ui.Icon(icon, 16, ui.Colors().Fg))
	b.SetIconSize(qt.NewQSize2(16, 16))
	b.SetFixedSize2(32, 32)
	b.SetToolTip(tip)
	b.SetFocusPolicy(qt.NoFocus)
	ui.SetCursor(b.QWidget, qt.PointingHandCursor)
	return b
}

// buildConfirm is the strip that asks before Clear history.
func (o *overlay) buildConfirm() *qt.QWidget {
	o.confirm = qt.NewQWidget2()
	outer := qt.NewQHBoxLayout(o.confirm)
	outer.SetContentsMargins(sheetPad, 0, sheetPad, kit.S3)
	strip := qt.NewQFrame2()
	kit.Name(strip.QObject, "kitConfirm")
	row := qt.NewQHBoxLayout(strip.QWidget)
	row.SetContentsMargins(kit.S4, kit.S2, kit.S2, kit.S2)
	row.SetSpacing(kit.S2)
	o.confirmText = qt.NewQLabel2()
	cancel := kit.Button("Cancel")
	cancel.SetFocusPolicy(qt.NoFocus)
	cancel.OnClicked(o.hideConfirm)
	clear := kit.Button("Clear")
	kit.Name(clear.QObject, "kitDanger")
	clear.SetFocusPolicy(qt.NoFocus)
	clear.OnClicked(o.clearAll)
	row.AddWidget2(o.confirmText.QWidget, 1)
	row.AddWidget(cancel.QWidget)
	row.AddWidget(clear.QWidget)
	outer.AddWidget(strip.QWidget)
	o.confirm.SetVisible(false)
	return o.confirm
}

func (o *overlay) buildFooter() *qt.QWidget {
	bar := qt.NewQFrame2()
	kit.Name(bar.QObject, "kitActionBar")
	row := qt.NewQHBoxLayout(bar.QWidget)
	row.SetContentsMargins(kit.S4, kit.S2, kit.S4, kit.S2)
	row.SetSpacing(kit.S3)
	o.result = newResultLine()
	row.AddWidget2(o.result.QWidget, 1)
	for _, h := range []struct {
		text string
		keys []string
	}{
		{"Move", []string{"←", "→"}},
		{"Copy", []string{"Enter"}},
		{"Save", []string{"Ctrl", "S"}},
		{"Forget", []string{"Del"}},
		{"Close", []string{"Esc"}},
	} {
		row.AddWidget(kit.Hint(h.text, h.keys...))
	}
	bar.SetMinimumHeight(40)
	o.footer = bar.QWidget
	return o.footer
}

// tileSize is the size of a tile for the current sheet width.
func (o *overlay) tileSize() image.Point {
	w := (o.sheetWidth() - 2*sheetPad - (columns-1)*gridGap) / columns
	return image.Pt(w, tileHeight(w))
}

func (o *overlay) sheetWidth() int {
	return max(320, min(sheetMaxWidth, o.win.Width()-2*sheetMargin))
}

// reload brings the grid in line with the store, keeping the selection
// and the scroll position. When the same captures are shown it updates
// the tiles in place; otherwise it makes them again.
func (o *overlay) reload() {
	if o.closing {
		return
	}
	all := o.store.List()
	o.total = len(all)
	o.entries = visible(all, o.shown)
	o.count.SetText(countText(o.total, o.store.Limit()))
	if o.selectedIndex() < 0 {
		o.selected = ""
		if len(o.entries) > 0 {
			o.selected = o.entries[0].ID
		}
	}
	o.dropStaleThumbs(all)
	if o.sameTiles() {
		for i, t := range o.tiles {
			t.e = o.entries[i]
			t.sync()
		}
		return
	}
	o.rebuildGrid()
	o.layout()
}

// sameTiles reports whether the tiles show the entries in o.entries, in
// order, so only their state needs updating.
func (o *overlay) sameTiles() bool {
	if len(o.tiles) != len(o.entries) || len(o.tiles) == 0 {
		return false
	}
	for i, t := range o.tiles {
		if t.e.ID != o.entries[i].ID {
			return false
		}
	}
	return true
}

// rebuildGrid makes the tiles again at the current tile size, keeping the
// scroll position.
func (o *overlay) rebuildGrid() {
	o.menu.Close()
	scroll := o.body.VerticalScrollBar().Value()
	o.tiles = nil
	o.tileWidth = o.tileSize().X
	o.body.SetWidget(o.buildGrid())
	o.body.VerticalScrollBar().SetValue(scroll)
}

// buildGrid lays the tiles out in day groups, or explains why there are
// none.
func (o *overlay) buildGrid() *qt.QWidget {
	content := qt.NewQWidget2()
	col := qt.NewQVBoxLayout(content)
	col.SetContentsMargins(sheetPad, 0, sheetPad, kit.S4)
	col.SetSpacing(kit.S2)
	if len(o.entries) == 0 {
		col.AddWidget(o.emptyLabel())
		return content
	}
	size := o.tileSize()
	now := time.Now()
	var grid *qt.QGridLayout
	day, n := "", 0
	for _, e := range o.entries {
		if d := dayLabel(now, e.Created); d != day {
			day, n = d, 0
			title := qt.NewQLabel3(day)
			kit.Name(title.QObject, "kitDay")
			if len(o.tiles) > 0 {
				col.AddSpacing(kit.S1)
			}
			col.AddWidget(title.QWidget)
			box := qt.NewQWidget2()
			grid = qt.NewQGridLayout(box)
			grid.SetContentsMargins(0, 0, 0, 0)
			grid.SetSpacing(gridGap)
			grid.QLayoutItem.SetAlignment(qt.AlignLeft | qt.AlignTop)
			col.AddWidget(box)
		}
		t := newTile(o, e, size)
		grid.AddWidget2(t.QWidget, n/columns, n%columns)
		o.tiles = append(o.tiles, t)
		n++
	}
	col.AddStretch()
	return content
}

func (o *overlay) emptyLabel() *qt.QWidget {
	text := "<b>Nothing here yet</b><br>Captures you take show up here."
	switch {
	case o.store.Limit() == 0:
		text = "<b>History is off</b><br>Set \"Remember recent captures\" above 0 in Settings."
	case o.total > 0:
		text = "<b>Nothing to show</b><br>No captures match this filter."
	}
	l := qt.NewQLabel3(text)
	kit.Name(l.QObject, "kitSubtitle")
	l.SetAlignment(qt.AlignCenter)
	l.SetMinimumHeight(140)
	return l.QWidget
}

// layout sizes the sheet to its content, up to the screen, and places it
// for the current slide.
func (o *overlay) layout() {
	if o.sheet == nil || o.win.Width() == 0 {
		return
	}
	w := o.sheetWidth()
	if o.tileSize().X != o.tileWidth {
		o.rebuildGrid() // the window changed size
	}
	chrome := o.grip.Height() + o.header.SizeHint().Height() + o.footer.SizeHint().Height()
	if o.confirm.IsVisible() {
		chrome += o.confirm.SizeHint().Height()
	}
	content := 0
	if c := o.body.Widget(); c != nil {
		content = c.SizeHint().Height()
	}
	body := max(80, min(content, o.win.Height()-sheetTopGap-sheetMargin-chrome))
	o.body.SetFixedHeight(body)
	o.sheet.SetFixedSize2(w, chrome+body)
	if o.stopAnim == nil { // not sliding: sit where the state says
		o.y = o.targetY(o.state)
	}
	o.sheet.Move((o.win.Width()-w)/2, o.y)
	o.sheet.Raise()
	o.menu.Raise()
}

// sheetRect is the sheet's place in the window.
func (o *overlay) sheetRect() image.Rectangle {
	x := (o.win.Width() - o.sheet.Width()) / 2
	return image.Rect(x, o.y, x+o.sheet.Width(), o.y+o.sheet.Height())
}

func (o *overlay) targetY(s sheetState) int {
	h := o.win.Height()
	switch s {
	case stateOpen:
		return h - sheetMargin - o.sheet.Height()
	case statePeek:
		return h - peekDp
	default:
		return h + 24
	}
}

func targetScrim(s sheetState) float64 {
	if s == stateOpen {
		return 1
	}
	return 0
}

// animate slides the sheet towards s, then calls done (nil for nothing).
func (o *overlay) animate(s sheetState, done func()) {
	o.state, o.afterAnim = s, done
	o.fromY, o.fromScrim, o.animStart = o.y, o.scrim, time.Now()
	if o.stopAnim == nil {
		o.stopAnim = o.win.Every(tickMs, o.step)
	}
}

// step moves the slide one frame on, easing out.
func (o *overlay) step() bool {
	p := min(1, float64(time.Since(o.animStart).Milliseconds())/animMs)
	e := 1 - (1-p)*(1-p)*(1-p)
	o.y = o.fromY + int(float64(o.targetY(o.state)-o.fromY)*e)
	o.scrim = o.fromScrim + (targetScrim(o.state)-o.fromScrim)*e
	o.sheet.Move((o.win.Width()-o.sheet.Width())/2, o.y)
	o.win.Update()
	if p < 1 {
		return true
	}
	o.stopAnim = nil
	if done := o.afterAnim; done != nil {
		o.afterAnim = nil
		done()
	}
	return false
}

// finish slides the sheet away and closes with r.
func (o *overlay) finish(r Result) {
	if o.closing {
		return
	}
	o.closing, o.outcome = true, r
	o.menu.Close()
	o.animate(stateHidden, o.win.Close)
}

// closed releases what the overlay holds; the window is going away.
func (o *overlay) closed() {
	o.unsubscribe()
	o.removeKeys()
	o.menu.Close() // removes its press hook
	if current == o {
		current = nil
	}
}

// selectedIndex is the selection's place in o.entries, or -1.
func (o *overlay) selectedIndex() int {
	return slices.IndexFunc(o.entries, func(e hist.Entry) bool { return e.ID == o.selected })
}

// selectedEntry returns the selection.
func (o *overlay) selectedEntry() (hist.Entry, bool) {
	if i := o.selectedIndex(); i >= 0 {
		return o.entries[i], true
	}
	return hist.Entry{}, false
}

// tileFor returns the tile showing the entry with id, or nil.
func (o *overlay) tileFor(id string) *tile {
	for _, t := range o.tiles {
		if t.e.ID == id {
			return t
		}
	}
	return nil
}

// selectID selects an entry and scrolls it into view.
func (o *overlay) selectID(id string) {
	o.selected = id
	o.syncTiles()
	if t := o.tileFor(id); t != nil {
		o.body.EnsureWidgetVisible3(t.QWidget, 0, 28)
	}
}

func (o *overlay) syncTiles() {
	for _, t := range o.tiles {
		t.sync()
	}
}

// tickBusy animates the spinners of entries being converted.
func (o *overlay) tickBusy() bool {
	for _, t := range o.tiles {
		if t.e.Busy {
			t.Update()
		}
	}
	if o.result.busy {
		o.result.icon.Update()
	}
	return true
}

// thumb returns an entry's thumbnail, loading it once.
func (o *overlay) thumb(e hist.Entry) *qt.QImage {
	if img, ok := o.thumbs[e.Thumb]; ok {
		return img
	}
	img, err := hist.LoadImage(e.Thumb)
	if err != nil {
		slog.Warn("could not load a history thumbnail", "file", e.Thumb, "err", err)
		img = image.NewRGBA(image.Rect(0, 0, 16, 10))
	}
	q := ui.QImage(img)
	o.thumbs[e.Thumb] = q
	return q
}

// dropStaleThumbs forgets thumbnails of entries that are gone.
func (o *overlay) dropStaleThumbs(entries []hist.Entry) {
	live := map[string]bool{}
	for _, e := range entries {
		live[e.Thumb] = true
	}
	for p := range o.thumbs {
		if !live[p] {
			delete(o.thumbs, p)
		}
	}
}

// Name of the folder a saved file is in, for "Shown in Screenshots".
func folderName(path string) string { return filepath.Base(filepath.Dir(path)) }
