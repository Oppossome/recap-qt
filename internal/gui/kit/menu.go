package kit

import (
	"image"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// MenuItem is one row of a Menu, or a divider when Separator is set.
type MenuItem struct {
	Icon []byte // IconVG data; nil for none
	// Label is the row's text; Keys is its shortcut, shown muted on the
	// right.
	Label, Keys string
	// Danger colours the row as a destructive action, such as Forget.
	Danger    bool
	Separator bool
	Do        func()
}

// Menu is a small popup menu drawn inside its parent widget rather than as
// a separate window, so it works on layer-shell surfaces and full-screen
// overlays. It closes on a press anywhere else in the window; the parent
// forwards keys with HandleKey.
type Menu struct {
	*qt.QFrame
	layout  *qt.QVBoxLayout
	rows    []menuRow // without separators
	current int
	// stopWatching removes the outside-press hook while the menu is open.
	stopWatching func()
}

// menuRow is a row's button and the item it runs.
type menuRow struct {
	button *qt.QPushButton
	item   MenuItem
}

const menuWidth = 196

// NewMenu returns a hidden menu inside parent.
func NewMenu(parent *qt.QWidget) *Menu {
	m := &Menu{QFrame: qt.NewQFrame(parent), current: -1}
	Name(m.QObject, "kitMenu")
	m.layout = vbox(m.QWidget, 0)
	m.layout.SetContentsMargins(S1, S1, S1, S1)
	m.SetFixedWidth(menuWidth)
	m.SetVisible(false)
	// Presses inside the menu must not reach what is under it.
	m.OnMousePressEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) {})
	return m
}

// Open shows items next to anchor (in the parent's coordinates): below
// it, or above it when there is no room below in the parent.
func (m *Menu) Open(items []MenuItem, anchor image.Rectangle) {
	m.clear()
	for _, it := range items {
		if it.Separator {
			m.layout.AddWidget(menuSeparator())
			continue
		}
		m.addRow(it)
	}
	m.AdjustSize()
	parent := m.ParentWidget()
	w, h := m.Width(), m.Height()
	x := max(S2, min(anchor.Min.X, parent.Width()-w-S2))
	y := anchor.Max.Y + S1
	if y+h > parent.Height()-S2 {
		y = max(S2, anchor.Min.Y-S1-h)
	}
	m.Move(x, y)
	m.SetVisible(true)
	m.Raise()
	m.setCurrent(0)
	if m.stopWatching == nil {
		m.stopWatching = ui.OnPressCapture(m.Window(), m.pressedAt)
	}
}

// pressedAt closes the menu when a press lands outside it.
func (m *Menu) pressedAt(global image.Point) {
	at := m.ParentWidget().MapFromGlobalWithQPoint(qt.NewQPoint2(global.X, global.Y))
	if !m.Contains(image.Pt(at.X(), at.Y())) {
		m.Close()
	}
}

// IsOpen reports whether the menu is showing.
func (m *Menu) IsOpen() bool { return m.IsVisible() }

// Close hides the menu.
func (m *Menu) Close() {
	if m.stopWatching != nil {
		m.stopWatching()
		m.stopWatching = nil
	}
	m.SetVisible(false)
}

// Contains reports whether p (in the parent's coordinates) is on the
// open menu.
func (m *Menu) Contains(p image.Point) bool {
	return m.IsVisible() && p.In(image.Rect(m.X(), m.Y(), m.X()+m.Width(), m.Y()+m.Height()))
}

// HandleKey moves through the open menu with the arrow keys, picks with
// Enter or Space and closes with Escape or Tab. It reports whether the
// key was used; every key is while the menu is open.
func (m *Menu) HandleKey(k ui.Key) bool {
	if !m.IsVisible() {
		return false
	}
	n := len(m.rows)
	switch {
	case k.Code == qt.Key_Down && n > 0:
		m.setCurrent((m.current + 1) % n)
	case k.Code == qt.Key_Up && n > 0:
		m.setCurrent((m.current + n - 1) % n)
	case (k.IsEnter() || k.Code == qt.Key_Space) && m.current >= 0:
		m.pick(m.current)
	case k.Code == qt.Key_Escape || k.Code == qt.Key_Tab:
		m.Close()
	}
	return true
}

func (m *Menu) addRow(it MenuItem) {
	i := len(m.rows)
	b := qt.NewQPushButton2()
	Name(b.QObject, "kitMenuItem")
	b.SetFocusPolicy(qt.NoFocus)
	pointer(b.QWidget)
	l := hbox(b.QWidget, 0, S3)
	l.SetContentsMargins(S2, 0, S2, 0)
	pal := ui.Colors()
	fg := pal.Muted()
	if it.Danger {
		fg = pal.Danger
	}
	icon := qt.NewQLabel2()
	icon.SetFixedSize2(16, 16)
	if it.Icon != nil {
		icon.SetPixmap(ui.Icon(it.Icon, 16, fg).Pixmap2(16, 16))
	}
	text := label(it.Label, "")
	if it.Danger {
		Name(text.QObject, "kitMenuDanger")
	}
	keys := label(it.Keys, "kitMenuKeys")
	for _, w := range []*qt.QWidget{icon.QWidget, text.QWidget, keys.QWidget} {
		w.SetAttribute(qt.WA_TransparentForMouseEvents)
	}
	l.AddWidget(icon.QWidget)
	l.AddWidget2(text.QWidget, 1)
	l.AddWidget(keys.QWidget)
	b.OnClicked(func() { m.pick(i) })
	b.OnEnterEvent(func(super func(*qt.QEnterEvent), ev *qt.QEnterEvent) {
		super(ev)
		m.setCurrent(i)
	})
	m.layout.AddWidget(b.QWidget)
	m.rows = append(m.rows, menuRow{button: b, item: it})
}

// pick closes the menu and runs the item.
func (m *Menu) pick(i int) {
	do := m.rows[i].item.Do
	m.Close()
	if do != nil {
		do()
	}
}

func (m *Menu) setCurrent(i int) {
	m.current = i
	for j, r := range m.rows {
		name := "kitMenuItem"
		if j == i {
			name = "kitMenuItemOn"
		}
		Restyle(r.button.QWidget, name)
	}
}

// clear removes the previous rows.
func (m *Menu) clear() {
	for m.layout.Count() > 0 {
		if w := m.layout.TakeAt(0).Widget(); w != nil {
			w.DeleteLater()
		}
	}
	m.rows, m.current = nil, -1
}

func menuSeparator() *qt.QWidget {
	box := qt.NewQWidget2()
	l := vbox(box, 0)
	l.SetContentsMargins(2, S1, 2, S1)
	line := qt.NewQFrame2()
	Name(line.QObject, "kitSep")
	line.SetFixedHeight(1)
	l.AddWidget(line.QWidget)
	return box
}
