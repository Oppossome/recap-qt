package ui

import (
	"image"

	"github.com/diamondburned/gotk4-layer-shell/pkg/gtk4layershell"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// LayerShellSupported reports whether the compositor supports
// wlr-layer-shell (KDE, wlroots compositors; not GNOME or X11). It must be
// called on the main thread after GTK is initialised.
func LayerShellSupported() bool {
	return gtk4layershell.IsSupported()
}

// MakeLayer turns w into a layer-shell surface. It must be called before w
// is realized (shown), and only when LayerShellSupported is true.
func MakeLayer(w *gtk.Window, o LayerOptions) {
	gtk4layershell.InitForWindow(w)
	gtk4layershell.SetNamespace(w, o.Namespace)
	// goshot's surfaces always sit above normal windows and panels.
	gtk4layershell.SetLayer(w, gtk4layershell.LayerShellLayerOverlay)
	setLayerAnchor(w, o.Anchor, o.Margins)
	SetLayerKeyboard(w, o.Keyboard)
	gtk4layershell.SetExclusiveZone(w, o.ExclusiveZone)
}

// setLayerAnchor sets a layer surface's anchors and margins.
func setLayerAnchor(w *gtk.Window, anchor Edges, m Margins) {
	gtk4layershell.SetAnchor(w, gtk4layershell.LayerShellEdgeLeft, anchor.Left)
	gtk4layershell.SetAnchor(w, gtk4layershell.LayerShellEdgeRight, anchor.Right)
	gtk4layershell.SetAnchor(w, gtk4layershell.LayerShellEdgeTop, anchor.Top)
	gtk4layershell.SetAnchor(w, gtk4layershell.LayerShellEdgeBottom, anchor.Bottom)
	gtk4layershell.SetMargin(w, gtk4layershell.LayerShellEdgeLeft, m.Left)
	gtk4layershell.SetMargin(w, gtk4layershell.LayerShellEdgeRight, m.Right)
	gtk4layershell.SetMargin(w, gtk4layershell.LayerShellEdgeTop, m.Top)
	gtk4layershell.SetMargin(w, gtk4layershell.LayerShellEdgeBottom, m.Bottom)
}

// SetLayerKeyboard changes whether a layer surface takes keyboard input.
func SetLayerKeyboard(w *gtk.Window, k Keyboard) {
	switch k {
	case KeyboardExclusive:
		gtk4layershell.SetKeyboardMode(w, gtk4layershell.LayerShellKeyboardModeExclusive)
	case KeyboardOnDemand:
		gtk4layershell.SetKeyboardMode(w, gtk4layershell.LayerShellKeyboardModeOnDemand)
	default:
		gtk4layershell.SetKeyboardMode(w, gtk4layershell.LayerShellKeyboardModeNone)
	}
}

// PlaceLayerAt anchors a layer surface's top-left corner at p, in global
// logical pixels, on the output containing p.
func PlaceLayerAt(w *gtk.Window, p image.Point) {
	m, ok := MonitorAt(p)
	if !ok {
		return
	}
	gtk4layershell.SetMonitor(w, m.Monitor)
	off := p.Sub(m.Bounds.Min)
	setLayerAnchor(w, Edges{Left: true, Top: true}, Margins{Left: off.X, Top: off.Y})
}
