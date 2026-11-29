package ui

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
)

// Key is a key press reduced to what goshot's shortcuts look at: the
// lower-cased keyval and the Shift, Ctrl and Alt modifiers.
type Key struct {
	Val  uint
	Mods gdk.ModifierType
}

// keyMods are the modifiers shortcuts distinguish.
const keyMods = gdk.ShiftMask | gdk.ControlMask | gdk.AltMask

// NewKey normalises a key press from GTK.
func NewKey(keyval uint, state gdk.ModifierType) Key {
	return Key{Val: gdk.KeyvalToLower(keyval), Mods: state & keyMods}
}

// Ctrl reports whether Control is held.
func (k Key) Ctrl() bool { return k.Mods&gdk.ControlMask != 0 }

// Shift reports whether Shift is held.
func (k Key) Shift() bool { return k.Mods&gdk.ShiftMask != 0 }

// Plain reports whether neither Control nor Alt is held.
func (k Key) Plain() bool { return k.Mods&(gdk.ControlMask|gdk.AltMask) == 0 }

// IsEnter reports whether k is Return or keypad Enter.
func (k Key) IsEnter() bool { return k.Val == gdk.KEY_Return || k.Val == gdk.KEY_KP_Enter }

// OnKey calls f for key presses reaching w; f returns true when it handled
// the key. capture runs f before focused children (such as text fields)
// see the key.
func OnKey(w *gtk.Widget, capture bool, f func(Key) bool) {
	ctrl := gtk.NewEventControllerKey()
	if capture {
		ctrl.SetPropagationPhase(gtk.PhaseCapture)
	}
	ctrl.ConnectKeyPressed(func(keyval, _ uint, state gdk.ModifierType) bool {
		return f(NewKey(keyval, state))
	})
	w.AddController(ctrl)
}
