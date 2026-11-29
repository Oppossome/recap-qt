package kit

import (
	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// MenuItem is one row of a Menu.
type MenuItem struct {
	Icon     []byte // IconVG data
	Label    string
	Shortcut string
	Enabled  bool
	Do       func()
	// Separator puts a divider above the row.
	Separator bool
}

// Menu is a dropdown panel of rows with an icon, a label and a shortcut,
// placed by its parent widget.
type Menu struct {
	*qt.QFrame
	layout *qt.QVBoxLayout
}

// NewMenu returns an empty, hidden menu inside parent.
func NewMenu(parent *qt.QWidget, width int) *Menu {
	m := &Menu{QFrame: qt.NewQFrame(parent)}
	Name(m.QObject, "kitMenu")
	m.layout = vbox(m.QWidget, 0)
	m.layout.SetContentsMargins(S1, S1, S1, S1)
	m.SetFixedWidth(width)
	m.SetVisible(false)
	return m
}

// SetItems replaces the rows and resizes the menu to fit them.
func (m *Menu) SetItems(items []MenuItem, rowHeight int) {
	for m.layout.Count() > 0 {
		it := m.layout.TakeAt(0)
		if w := it.Widget(); w != nil {
			w.DeleteLater()
		}
	}
	fg := ui.Colors().Fg
	for _, it := range items {
		if it.Separator {
			sep := qt.NewQFrame2()
			Name(sep.QObject, "kitSep")
			sep.SetFixedHeight(1)
			m.layout.AddSpacing(S1)
			m.layout.AddWidget(sep.QWidget)
			m.layout.AddSpacing(S1)
		}
		row := qt.NewQPushButton2()
		Name(row.QObject, "kitMenuRow")
		row.SetFixedHeight(rowHeight)
		row.SetEnabled(it.Enabled)
		row.SetFocusPolicy(qt.NoFocus)
		pointer(row.QWidget)
		l := hbox(row.QWidget, 0, S2)
		l.SetContentsMargins(S2, 0, S2, 0)
		icon := qt.NewQLabel2()
		icon.SetPixmap(ui.Icon(it.Icon, 16, fg).Pixmap3(qt.NewQSize2(16, 16), 2))
		text := label(it.Label, "")
		keys := label(it.Shortcut, "kitHint")
		for _, w := range []*qt.QWidget{icon.QWidget, text.QWidget, keys.QWidget} {
			w.SetAttribute(qt.WA_TransparentForMouseEvents)
		}
		l.AddWidget(icon.QWidget)
		l.AddWidget2(text.QWidget, 1)
		l.AddWidget(keys.QWidget)
		if it.Do != nil {
			row.OnClicked(it.Do)
		}
		m.layout.AddWidget(row.QWidget)
	}
	m.AdjustSize()
}

// Toast is a short message shown over a window, then hidden.
type Toast struct {
	*qt.QLabel
	bottom int
	stop   func()
}

// NewToast returns a hidden toast centred bottom margin pixels above the
// bottom of parent.
func NewToast(parent *qt.QWidget, bottom int) *Toast {
	t := &Toast{QLabel: Badge(""), bottom: bottom}
	t.SetParent(parent)
	t.SetVisible(false)
	return t
}

// Show displays msg for two seconds. It must be called on the main thread.
func (t *Toast) Show(msg string) {
	if t.stop != nil {
		t.stop()
	}
	t.SetText(msg)
	t.AdjustSize()
	parent := t.ParentWidget()
	t.Move((parent.Width()-t.Width())/2, parent.Height()-t.bottom-t.Height())
	t.SetVisible(true)
	t.Raise()
	t.stop = ui.Every(2000, func() bool {
		t.SetVisible(false)
		t.stop = nil
		return false
	})
}
