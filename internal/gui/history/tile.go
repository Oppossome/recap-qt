package history

import (
	"image"
	"math"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	hist "github.com/Oppossome/recap-qt/internal/history"
)

// Tile layout, in logical pixels.
const (
	tilePad    = 4  // between the tile's edge and the thumbnail
	metaHeight = 22 // the name and size line under the thumbnail
	tileRadius = 8
	thumbRound = 5
	chipFontPx = 10
)

// tileHeight fits a 16:10 thumbnail and the name line in a tile w wide.
func tileHeight(w int) int { return tilePad + cardHeight(w) + metaHeight }

func cardHeight(w int) int { return (w - 2*tilePad) * 10 / 16 }

// tile is one capture in the grid: its thumbnail with chips, and Copy,
// Save and ⋯ over it while hovered or selected.
type tile struct {
	*qt.QWidget
	o       *overlay
	e       hist.Entry
	hovered bool
	pressAt *qt.QPointF

	pill    *kit.ToolPill
	copyBtn *qt.QToolButton
	saveBtn *qt.QToolButton
	moreBtn *qt.QToolButton
}

func newTile(o *overlay, e hist.Entry, size image.Point) *tile {
	t := &tile{QWidget: qt.NewQWidget2(), o: o, e: e}
	t.SetFixedSize2(size.X, size.Y)
	ui.SetCursor(t.QWidget, qt.OpenHandCursor)
	t.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p := ui.NewPainter(t.QWidget)
		defer p.End()
		t.paint(p)
	})
	t.OnEnterEvent(func(super func(*qt.QEnterEvent), ev *qt.QEnterEvent) {
		super(ev)
		t.hovered = true
		t.sync()
	})
	t.OnLeaveEvent(func(super func(*qt.QEvent), ev *qt.QEvent) {
		super(ev)
		t.hovered = false
		t.sync()
	})
	t.connectPointer()

	t.pill = kit.NewToolPill()
	t.pill.SetParent(t.QWidget)
	t.copyBtn = t.pill.AddTool(icons.ContentContentCopy, "Copy (Enter)", false)
	t.copyBtn.OnClicked(func() { o.copy(t.e, false) })
	t.saveBtn = t.pill.AddTool(icons.FileFileDownload, "Save (Ctrl+S)", false)
	t.saveBtn.OnClicked(func() { o.saveOrReveal(t.e) })
	t.moreBtn = t.pill.AddTool(icons.NavigationMoreHoriz, "More (Menu)", false)
	t.moreBtn.OnClicked(func() {
		o.selectID(t.e.ID)
		o.openMenu(t.e, t.moreBtn.QWidget)
	})
	t.pill.AdjustSize()
	card := t.cardRect()
	t.pill.Move(card.Min.X+(card.Dx()-t.pill.Width())/2, card.Min.Y+(card.Dy()-t.pill.Height())/2)
	t.sync()
	return t
}

// connectPointer selects on press, drags out past the drag distance,
// copies and closes on double-click and opens the menu on right-click.
func (t *tile) connectPointer() {
	t.OnMousePressEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		t.o.selectID(t.e.ID)
		if ev.Button() == qt.LeftButton && !t.e.Busy {
			t.pressAt = ev.Position()
		}
	})
	t.OnMouseMoveEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if t.pressAt == nil {
			return
		}
		pos := ev.Position()
		if math.Hypot(pos.X()-t.pressAt.X(), pos.Y()-t.pressAt.Y()) < float64(qt.QApplication_StartDragDistance()) {
			return
		}
		t.pressAt = nil
		// Start the drag from the event loop, not from inside this
		// handler: the grid may be rebuilt while the drag runs, which
		// deletes this tile.
		o, e := t.o, t.e
		o.win.Post(func() { o.startDrag(e) })
	})
	t.OnMouseReleaseEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) { t.pressAt = nil })
	t.OnMouseDoubleClickEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if ev.Button() == qt.LeftButton {
			t.o.copy(t.e, true)
		}
	})
	t.OnContextMenuEvent(func(_ func(*qt.QContextMenuEvent), ev *qt.QContextMenuEvent) {
		t.o.selectID(t.e.ID)
		at := ev.Pos()
		t.o.openMenuAt(t.e, t.QWidget, image.Rect(at.X(), at.Y(), at.X(), at.Y()))
	})
}

func (t *tile) selected() bool { return t.o.selected == t.e.ID }

// actionsShown reports whether Copy, Save and ⋯ cover the thumbnail.
func (t *tile) actionsShown() bool { return (t.hovered || t.selected()) && !t.e.Busy }

// sync brings the buttons in line with the entry and the tile's state.
func (t *tile) sync() {
	pal := ui.Colors()
	primary := kit.PrimaryAction(t.e.Copied, t.e.Saved != "")
	styleTool(t.copyBtn, icons.ContentContentCopy, primary == kit.MainCopy, pal)
	if t.e.Saved != "" {
		styleTool(t.saveBtn, icons.FileFolderOpen, false, pal)
		t.saveBtn.SetToolTip("Show in folder (Ctrl+S)")
	} else {
		styleTool(t.saveBtn, icons.FileFileDownload, primary == kit.MainSave, pal)
		t.saveBtn.SetToolTip("Save (Ctrl+S)")
	}
	t.pill.SetVisible(t.actionsShown())
	t.Update()
}

func styleTool(b *qt.QToolButton, icon []byte, primary bool, pal ui.Palette) {
	name, fg := "kitTool", pal.Fg
	if primary {
		name, fg = "kitToolPrimary", pal.AccentFg
	}
	kit.Restyle(b.QWidget, name)
	b.SetIcon(ui.Icon(icon, 16, fg))
}

// cardRect is where the thumbnail goes.
func (t *tile) cardRect() image.Rectangle {
	return image.Rect(tilePad, tilePad, t.Width()-tilePad, tilePad+cardHeight(t.Width()))
}

func (t *tile) paint(p *qt.QPainter) {
	pal := ui.Colors()
	r := image.Rect(0, 0, t.Width(), t.Height())
	ui.FillRRect(p, r, tileRadius, pal.Surface())
	if t.selected() {
		ui.StrokeRRect(p, r, tileRadius, pal.Accent)
		ui.StrokeRRect(p, r.Inset(1), tileRadius-1, pal.Accent)
	} else {
		ui.StrokeRRect(p, r, tileRadius, pal.Border)
	}

	card := t.cardRect()
	ui.ClipRRect(p, card, thumbRound)
	p.SetRenderHint(qt.QPainter__SmoothPixmapTransform)
	img := t.o.thumb(t.e)
	p.DrawImage(ui.QRectF(card), img, ui.QRectF(coverRect(image.Pt(img.Width(), img.Height()), card.Size())))
	if t.e.Busy {
		ui.FillRect(p, card, ui.WithAlpha(pal.Bg, 0.66))
		paintSpinner(p, card)
	} else if t.actionsShown() {
		ui.FillRect(p, card, ui.WithAlpha(pal.Bg, 0.58))
	}
	p.Restore()
	t.paintChips(p, card)
	t.paintMeta(p, card)
}

// coverRect is the part of an image of size src that fills an area of
// size dst, keeping the aspect ratio: the middle, cropped on two sides.
func coverRect(src, dst image.Point) image.Rectangle {
	if src.X <= 0 || src.Y <= 0 || dst.X <= 0 || dst.Y <= 0 {
		return image.Rectangle{Max: src}
	}
	if src.X*dst.Y > dst.X*src.Y { // wider than the area: crop the sides
		w := src.Y * dst.X / dst.Y
		x := (src.X - w) / 2
		return image.Rect(x, 0, x+w, src.Y)
	}
	h := src.X * dst.Y / dst.X
	y := (src.Y - h) / 2
	return image.Rect(0, y, src.X, y+h)
}

// paintChips draws the chips left to right, as many as fit.
func (t *tile) paintChips(p *qt.QPainter, card image.Rectangle) {
	pal := ui.Colors()
	x := card.Min.X + 4
	for _, text := range chipTexts(t.e) {
		fits := true
		ui.DrawBadge(p, text, chipFontPx, ui.WithAlpha(pal.Bg, 0.85), func(size image.Point) image.Point {
			if x+size.X > card.Max.X-4 {
				fits = false
				return image.Pt(-1000, -1000) // drawn off the tile
			}
			at := image.Pt(x, card.Min.Y+4)
			x += size.X + 3
			return at
		})
		if !fits {
			return
		}
	}
}

// paintMeta draws the name or time on the left and the size on the right.
func (t *tile) paintMeta(p *qt.QPainter, card image.Rectangle) {
	pal := ui.Colors()
	line := image.Rect(card.Min.X+2, card.Max.Y, card.Max.X-2, t.Height())
	p.Save()
	font := ui.Font(11, false)
	p.SetFont(font)
	m := qt.NewQFontMetrics(font)
	defer m.Delete()
	size := ui.FormatBytes(t.e.Size)
	sizeW := m.HorizontalAdvance(size)
	p.SetPen(ui.QColor(pal.Muted()))
	p.DrawText7(line.Max.X-sizeW, line.Min.Y, sizeW, line.Dy(), int(qt.AlignVCenter|qt.AlignRight), size)
	name := m.ElidedText(tileName(t.e), qt.ElideMiddle, line.Dx()-sizeW-8)
	p.SetPen(ui.QColor(pal.Fg))
	p.DrawText7(line.Min.X, line.Min.Y, line.Dx()-sizeW-8, line.Dy(), int(qt.AlignVCenter|qt.AlignLeft), name)
	p.Restore()
}

// paintSpinner draws a turning arc and "Converting…" in the middle of r.
func paintSpinner(p *qt.QPainter, r image.Rectangle) {
	pal := ui.Colors()
	cx, cy := r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2-8
	ui.PaintSpinner(p, image.Rect(cx-8, cy-8, cx+8, cy+8), pal.Accent)
	p.Save()
	p.SetFont(ui.Font(11, true))
	p.SetPen(ui.QColor(pal.Fg))
	p.DrawText7(r.Min.X, cy+12, r.Dx(), 16, int(qt.AlignCenter), "Converting…")
	p.Restore()
}
