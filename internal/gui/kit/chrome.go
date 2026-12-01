package kit

import (
	"image"
	"image/color"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// Keycap shows a key name as a keycap, for shortcut hints.
func Keycap(key string) *qt.QLabel {
	k := label(key, "kitKey")
	k.SetSizePolicy2(qt.QSizePolicy__Fixed, qt.QSizePolicy__Fixed)
	return k
}

// Hint shows keycaps followed by what they do, such as [Space] Play.
func Hint(text string, keys ...string) *qt.QWidget {
	w := qt.NewQWidget2()
	l := hbox(w, 0, 3)
	for _, k := range keys {
		l.AddWidget(Keycap(k).QWidget)
	}
	if text != "" {
		l.AddSpacing(2)
		l.AddWidget(label(text, "kitHint").QWidget)
	}
	return w
}

// ActionBar is the footer of every window: status and hints on the left,
// Cancel and one primary action on the right.
type ActionBar struct {
	*qt.QFrame
	status  *qt.QHBoxLayout
	Cancel  *qt.QPushButton
	Primary *qt.QPushButton
}

// NewActionBar returns a footer with the two buttons labelled.
func NewActionBar(cancel, primary string) *ActionBar {
	a := &ActionBar{QFrame: qt.NewQFrame2()}
	Name(a.QObject, "kitActionBar")
	l := hbox(a.QWidget, 0, S2)
	l.SetContentsMargins(S4, S3, S4, S3)
	status := qt.NewQWidget2()
	a.status = hbox(status, 0, S4)
	a.status.AddStretch()
	l.AddWidget2(status, 1)
	a.Cancel = Button(cancel)
	a.Primary = PrimaryButton(primary)
	l.AddWidget(a.Cancel.QWidget)
	l.AddWidget(a.Primary.QWidget)
	return a
}

// AddStatus appends a widget, such as a hint or a status label, to the
// left-hand side of the bar.
func (a *ActionBar) AddStatus(w *qt.QWidget) {
	a.status.InsertWidget(a.status.Count()-1, w)
}

// NewStage returns the canvas previews sit on: the theme's base colour
// with a faint 16px dot grid. paint (nil for none) draws the content on
// top, in widget coordinates.
func NewStage(paint func(p *qt.QPainter, size image.Point)) *qt.QWidget {
	w := qt.NewQWidget2()
	w.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p := ui.NewPainter(w)
		defer p.End()
		size := image.Pt(w.Width(), w.Height())
		PaintStage(p, size)
		if paint != nil {
			paint(p, size)
		}
	})
	return w
}

// PaintStage fills size with the stage background.
func PaintStage(p *qt.QPainter, size image.Point) {
	pal := ui.Colors()
	r := image.Rectangle{Max: size}
	ui.FillRect(p, r, pal.Base)
	p.FillRect(ui.QRectF(r), dotGrid(pal.Border))
}

// dotTile caches the 16px dot-grid brush for one dot colour.
var dotTile struct {
	colour color.NRGBA
	brush  *qt.QBrush
}

// dotGrid returns a brush that tiles a dot of colour c every 16px,
// offset 8px from the origin.
func dotGrid(c color.NRGBA) *qt.QBrush {
	if dotTile.brush != nil && dotTile.colour == c {
		return dotTile.brush
	}
	tile := image.NewRGBA(image.Rect(0, 0, 16, 16))
	tile.Set(8, 8, c)
	if dotTile.brush != nil {
		dotTile.brush.Delete()
	}
	dotTile.colour, dotTile.brush = c, qt.NewQBrush8(ui.QImage(tile))
	return dotTile.brush
}

// Badge is a small pill shown over a stage, such as an image size or a
// frame counter. It lets clicks through to what is under it.
func Badge(text string) *qt.QLabel {
	l := label(text, "kitBadge")
	l.SetAttribute(qt.WA_TransparentForMouseEvents)
	return l
}

// Sidebar is the page list of a window with several pages.
type Sidebar struct {
	*qt.QListWidget
}

// SidebarItem is one page in a Sidebar.
type SidebarItem struct {
	Icon  []byte // IconVG data
	Label string
}

// NewSidebar returns a sidebar with the first item selected.
func NewSidebar(items []SidebarItem) *Sidebar {
	s := &Sidebar{QListWidget: qt.NewQListWidget2()}
	Name(s.QObject, "kitSidebar")
	s.SetFixedWidth(196)
	s.SetIconSize(qt.NewQSize2(16, 16))
	s.SetFrameShape(qt.QFrame__NoFrame)
	fg := ui.Colors().Muted()
	s.SetSpacing(1)
	for _, it := range items {
		item := qt.NewQListWidgetItem9(ui.Icon(it.Icon, 16, fg), it.Label, s.QListWidget)
		// Stylesheet heights do not apply to list items.
		item.SetSizeHint(qt.NewQSize2(0, 34))
	}
	s.SetCurrentRow(0)
	return s
}

// ToolPill is a floating toolbar of icon buttons; the checkable ones form
// one exclusive group, like annotation tools.
type ToolPill struct {
	*qt.QFrame
	layout *qt.QHBoxLayout
	group  *qt.QButtonGroup
}

// NewToolPill returns an empty tool pill.
func NewToolPill() *ToolPill {
	t := &ToolPill{QFrame: qt.NewQFrame2()}
	Name(t.QObject, "kitToolPill")
	t.layout = hbox(t.QWidget, S1, 2)
	t.SetSizePolicy2(qt.QSizePolicy__Fixed, qt.QSizePolicy__Fixed)
	t.group = qt.NewQButtonGroup2(t.QObject)
	t.group.SetExclusive(true)
	return t
}

// AddTool appends an icon button that never takes keyboard focus.
// Checkable buttons join the exclusive tool group.
func (t *ToolPill) AddTool(icon []byte, tooltip string, checkable bool) *qt.QToolButton {
	b := qt.NewQToolButton2()
	Name(b.QObject, "kitTool")
	b.SetIcon(ui.Icon(icon, 16, ui.Colors().Fg))
	b.SetIconSize(qt.NewQSize2(16, 16))
	b.SetToolTip(tooltip)
	b.SetFixedSize2(32, 32)
	b.SetCheckable(checkable)
	b.SetFocusPolicy(qt.NoFocus)
	pointer(b.QWidget)
	if checkable {
		t.group.AddButton(b.QAbstractButton)
	}
	t.layout.AddWidget(b.QWidget)
	return b
}

// AddSeparator appends a thin vertical divider and returns it, for
// showing and hiding it with the buttons after it.
func (t *ToolPill) AddSeparator() *qt.QWidget {
	sep := qt.NewQFrame2()
	Name(sep.QObject, "kitSep")
	sep.SetFixedSize2(1, 20)
	// Margins rather than layout spacing, so hiding the divider hides its
	// gap too.
	box := qt.NewQWidget2()
	l := hbox(box, 0, 0)
	l.SetContentsMargins(S1, 0, S1, 0)
	l.AddWidget(sep.QWidget)
	t.layout.AddWidget(box)
	return box
}
