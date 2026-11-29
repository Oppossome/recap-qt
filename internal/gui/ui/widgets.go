package ui

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"github.com/diamondburned/gotk4/pkg/pango"
)

var cursors = map[string]*gdk.Cursor{}

// Cursor returns the named cursor ("pointer", "crosshair", …), creating it
// once. Setting the same object again is free; a new object each time
// would push a cursor update to the compositor on every pointer event. It
// must be called on the main thread.
func Cursor(name string) *gdk.Cursor {
	c, ok := cursors[name]
	if !ok {
		c = gdk.NewCursorFromName(name, nil)
		cursors[name] = c
	}
	return c
}

// SetMargins gives w the same margin on all four sides.
func SetMargins(w *gtk.Widget, n int) {
	w.SetMarginTop(n)
	w.SetMarginBottom(n)
	w.SetMarginStart(n)
	w.SetMarginEnd(n)
}

// Heading is a section title in a settings-style panel.
func Heading(text string) *gtk.Label {
	l := gtk.NewLabel(text)
	l.AddCSSClass("heading")
	l.AddCSSClass("accent")
	l.SetXAlign(0)
	l.SetMarginTop(18)
	l.SetMarginBottom(8)
	return l
}

// NewMenuRow is a flat menu button: an optional icon, a label and a muted
// shortcut hint on the right.
func NewMenuRow(icon []byte, label, hint string, enabled bool) *gtk.Button {
	row := gtk.NewBox(gtk.OrientationHorizontal, 10)
	if icon != nil {
		fg := Colors().Fg
		if !enabled {
			fg = WithAlpha(fg, 0.5)
		}
		row.Append(NewIcon(icon, 16, fg))
	}
	l := gtk.NewLabel(label)
	l.SetXAlign(0)
	l.SetHExpand(true)
	h := gtk.NewLabel(hint)
	h.AddCSSClass("muted")
	h.AddCSSClass("caption")
	row.Append(l)
	row.Append(h)

	btn := gtk.NewButton()
	btn.SetChild(row)
	btn.AddCSSClass("flat")
	btn.SetSensitive(enabled)
	btn.SetFocusOnClick(false)
	btn.SetCursor(Cursor("pointer"))
	return btn
}

// toastMs is how long a toast stays.
const toastMs = 2500

// Toast is a short status message over a window's content.
type Toast struct {
	*gtk.Label
	win  *Window
	stop func()
}

// NewToast creates a hidden toast for win; add Label as an overlay child.
// pill gives it fully rounded ends.
func NewToast(win *Window, pill bool) *Toast {
	l := gtk.NewLabel("")
	l.AddCSSClass("chip")
	if pill {
		l.AddCSSClass("pill")
	}
	l.SetEllipsize(pango.EllipsizeEnd)
	l.SetMaxWidthChars(32)
	l.SetVisible(false)
	l.SetCanTarget(false)
	return &Toast{Label: l, win: win}
}

// Show displays msg for a few seconds, replacing any message showing.
func (t *Toast) Show(msg string) {
	if t.stop != nil {
		t.stop()
	}
	t.SetText(msg)
	t.SetVisible(true)
	t.stop = t.win.Every(toastMs, func() bool {
		t.SetVisible(false)
		t.stop = nil
		return false
	})
}
