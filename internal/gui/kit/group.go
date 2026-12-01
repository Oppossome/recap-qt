package kit

import (
	"image"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// Group is a card of rows separated by 1px dividers. Hidden rows take no
// divider, so rows can come and go with the context.
type Group struct {
	*qt.QFrame
	layout *qt.QVBoxLayout
	rows   []*qt.QWidget
}

// NewGroup returns an empty group card.
func NewGroup() *Group {
	g := &Group{QFrame: qt.NewQFrame2()}
	Name(g.QObject, "kitGroup")
	g.layout = vbox(g.QWidget, 0)
	g.OnPaintEvent(func(super func(*qt.QPaintEvent), ev *qt.QPaintEvent) {
		super(ev)
		g.paintDividers()
	})
	return g
}

// Add appends a row (any widget) to the group.
func (g *Group) Add(row *qt.QWidget) {
	g.rows = append(g.rows, row)
	g.layout.AddWidget(row)
}

// paintDividers draws a line above every visible row but the first.
func (g *Group) paintDividers() {
	p := ui.NewPainter(g.QWidget)
	defer p.End()
	border := ui.Colors().Border
	first := true
	for _, r := range g.rows {
		if r.IsHidden() {
			continue
		}
		if !first {
			y := r.Y()
			ui.FillRect(p, image.Rect(1, y, g.Width()-1, y+1), border)
		}
		first = false
	}
}

// GroupTitle is the small muted heading above a group.
func GroupTitle(text string) *qt.QLabel { return label(text, "kitGroupTitle") }

// PageTitle is a page heading with a muted subtitle below it.
func PageTitle(title, subtitle string) *qt.QWidget {
	w := qt.NewQWidget2()
	l := vbox(w, S1)
	l.AddWidget(label(title, "kitPageTitle").QWidget)
	if subtitle != "" {
		sub := label(subtitle, "kitSubtitle")
		sub.SetWordWrap(true)
		l.AddWidget(sub.QWidget)
	}
	return w
}

// Note is muted help text under a group.
func Note(text string) *qt.QLabel {
	n := label(text, "kitNote")
	n.SetWordWrap(true)
	n.SetContentsMargins(S1, S2, S1, 0)
	return n
}

// ScrollPage wraps page in a frameless area that scrolls vertically.
func ScrollPage(page *qt.QWidget) *qt.QScrollArea {
	area := qt.NewQScrollArea2()
	area.SetWidgetResizable(true)
	area.SetHorizontalScrollBarPolicy(qt.ScrollBarAlwaysOff)
	area.SetFrameShape(qt.QFrame__NoFrame)
	area.SetWidget(page)
	return area
}
