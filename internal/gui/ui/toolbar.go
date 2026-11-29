package ui

import (
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// Toolbar metrics in logical pixels.
const (
	ToolbarPadDp    = 6
	ToolbarRadiusDp = 10
	ButtonDp        = 34
	IconDp          = 20
	ButtonRadiusDp  = 6
	separatorDp     = 24
	separatorGapDp  = 6
	buttonGapDp     = 2
)

// NewToolbar returns a horizontal box styled as a toolbar panel.
func NewToolbar() *gtk.Box {
	box := gtk.NewBox(gtk.OrientationHorizontal, 0)
	box.AddCSSClass("goshot-toolbar")
	return box
}

// NewSeparator returns a vertical divider between toolbar groups.
func NewSeparator() *gtk.Separator {
	sep := gtk.NewSeparator(gtk.OrientationVertical)
	sep.SetVAlign(gtk.AlignCenter)
	return sep
}

// NewIconButton returns a square toolbar button showing icon (IconVG data)
// with a tooltip. onClick runs on the main thread.
func NewIconButton(icon []byte, tooltip string, onClick func()) *gtk.Button {
	btn := gtk.NewButton()
	btn.SetChild(NewIcon(icon, IconDp, Colors().Fg))
	StyleIconButton(&btn.Widget, tooltip)
	if onClick != nil {
		btn.ConnectClicked(onClick)
	}
	return btn
}

// NewIconToggle returns a square toolbar toggle button; it shows the accent
// fill while active.
func NewIconToggle(icon []byte, tooltip string) *gtk.ToggleButton {
	btn := gtk.NewToggleButton()
	btn.SetChild(NewIcon(icon, IconDp, Colors().Fg))
	StyleIconButton(&btn.Widget, tooltip)
	return btn
}

// StyleIconButton gives w the square toolbar button look, a tooltip and a
// pointer cursor.
func StyleIconButton(w *gtk.Widget, tooltip string) {
	w.AddCSSClass("icon")
	w.SetTooltipText(tooltip)
	w.SetFocusOnClick(false)
	w.SetVAlign(gtk.AlignCenter)
	w.SetCursor(Cursor("pointer"))
}

// SetActive shows or hides the accent fill on a toolbar button without
// making it a toggle.
func SetActive(w *gtk.Widget, active bool) {
	if active {
		w.AddCSSClass("active")
	} else {
		w.RemoveCSSClass("active")
	}
}
