package ui

import (
	qt "github.com/mappu/miqt/qt6"
)

// Key is a key press reduced to what goshot's shortcuts look at: Qt's key
// code (which is the same for a letter with and without Shift) and the
// Shift, Ctrl and Alt modifiers.
type Key struct {
	Code qt.Key
	Mods qt.KeyboardModifier
}

// keyMods are the modifiers shortcuts distinguish.
const keyMods = qt.ShiftModifier | qt.ControlModifier | qt.AltModifier

// NewKey normalises a key press.
func NewKey(code qt.Key, mods qt.KeyboardModifier) Key {
	return Key{Code: code, Mods: mods & keyMods}
}

// KeyOf reads a key press from a Qt key event.
func KeyOf(ev *qt.QKeyEvent) Key {
	return NewKey(qt.Key(ev.Key()), ev.Modifiers())
}

// Ctrl reports whether Control is held.
func (k Key) Ctrl() bool { return k.Mods&qt.ControlModifier != 0 }

// Shift reports whether Shift is held.
func (k Key) Shift() bool { return k.Mods&qt.ShiftModifier != 0 }

// Plain reports whether neither Control nor Alt is held.
func (k Key) Plain() bool { return k.Mods&(qt.ControlModifier|qt.AltModifier) == 0 }

// IsEnter reports whether k is Return or keypad Enter.
func (k Key) IsEnter() bool { return k.Code == qt.Key_Return || k.Code == qt.Key_Enter }

// OnKey calls f for key presses that reach w after its focused children
// have had them; f returns true when it handled the key. w must have been
// constructed from Go.
func OnKey(w *qt.QWidget, f func(Key) bool) {
	w.OnKeyPressEvent(func(super func(*qt.QKeyEvent), ev *qt.QKeyEvent) {
		if !f(KeyOf(ev)) {
			super(ev)
		}
	})
}

// OnKeyCapture calls f for key presses anywhere in the window w before
// its focused children (such as text fields) see them; f returns true to
// stop the key there. The returned function removes the hook; call it
// when the window closes.
func OnKeyCapture(w *qt.QWidget, f func(Key) bool) (remove func()) {
	filter := qt.NewQObject()
	filter.OnEventFilter(func(super func(*qt.QObject, *qt.QEvent) bool, watched *qt.QObject, ev *qt.QEvent) bool {
		if ev.Type() != qt.QEvent__KeyPress || !watched.IsWidgetType() {
			return super(watched, ev)
		}
		target := qt.UnsafeNewQWidget(watched.UnsafePointer())
		if target.Window().UnsafePointer() != w.UnsafePointer() {
			return super(watched, ev)
		}
		if f(KeyOf(qt.UnsafeNewQKeyEvent(ev.UnsafePointer()))) {
			return true
		}
		return super(watched, ev)
	})
	app := qt.QCoreApplication_Instance()
	app.InstallEventFilter(filter)
	return func() {
		app.RemoveEventFilter(filter)
		filter.DeleteLater()
	}
}
