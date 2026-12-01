// Package kit holds recap-qt's design-system widgets, built from the tokens
// in doc/design-system/system.css: group cards of rows, switches,
// segmented buttons, sliders with value pills, shortcut recorders,
// swatches, keycaps, the footer action bar, the stage canvas, the sidebar
// and the floating tool pill. Every constructor must be called on the
// main thread.
package kit

import (
	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// Spacing and radii from the design tokens, in logical pixels.
const (
	S1 = 4
	S2 = 8
	S3 = 12
	S4 = 16
	S5 = 20
	S6 = 24

	RadiusSm  = 6
	RadiusMd  = 8
	RowHeight = 48
)

// hbox returns a horizontal layout on w with the given margins and spacing.
func hbox(w *qt.QWidget, margin, spacing int) *qt.QHBoxLayout {
	l := qt.NewQHBoxLayout(w)
	l.SetContentsMargins(margin, margin, margin, margin)
	l.SetSpacing(spacing)
	return l
}

// vbox returns a vertical layout on w with no margins and the given spacing.
func vbox(w *qt.QWidget, spacing int) *qt.QVBoxLayout {
	l := qt.NewQVBoxLayout(w)
	l.SetContentsMargins(0, 0, 0, 0)
	l.SetSpacing(spacing)
	return l
}

// label returns a QLabel with an object name for styling.
func label(text, name string) *qt.QLabel {
	l := qt.NewQLabel3(text)
	if name != "" {
		Name(l.QObject, name)
	}
	return l
}

// pointer gives w the pointing-hand cursor used by clickable controls.
func pointer(w *qt.QWidget) {
	ui.SetCursor(w, qt.PointingHandCursor)
}

// Name sets the object name the kit stylesheet selects on, for widgets
// built outside kit: "kitPlay" (round accent button), "kitIO" (small
// monospace button), "kitMono" (monospace label), "kitReadout" (muted
// small label), "kitPrimary" and the others listed in style.go.
func Name(o *qt.QObject, name string) {
	o.SetObjectName(*qt.NewQAnyStringView3(name))
}

// checkOnly checks buttons[i] (-1 for none) and unchecks the rest of an
// exclusive group. Such a group refuses to uncheck its last checked
// button, so the rule is lifted while updating.
func checkOnly[B interface{ SetChecked(bool) }](group *qt.QButtonGroup, buttons []B, i int) {
	group.SetExclusive(false)
	for j, b := range buttons {
		b.SetChecked(j == i)
	}
	group.SetExclusive(true)
}

// Restyle changes w's object name and applies the stylesheet rules for the
// new name; a plain Name after the widget is shown would not restyle it.
func Restyle(w *qt.QWidget, name string) {
	if w.ObjectName() == name {
		return
	}
	Name(w.QObject, name)
	w.Style().Unpolish(w)
	w.Style().Polish(w)
}
