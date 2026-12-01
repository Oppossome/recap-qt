package kit

import (
	qt "github.com/mappu/miqt/qt6"
)

// ShortcutEdit records a key combination: click it, press the keys. The
// clear button disables the shortcut. Values use Qt's portable text, such
// as "Ctrl+Shift+4", "Shift+Print" or "Meta+S".
type ShortcutEdit struct {
	*qt.QWidget
	edit     *qt.QKeySequenceEdit
	onChange []func(string)
}

// NewShortcutEdit returns a recorder showing value ("" for none).
func NewShortcutEdit(value string) *ShortcutEdit {
	s := &ShortcutEdit{QWidget: qt.NewQWidget2(), edit: qt.NewQKeySequenceEdit2()}
	l := hbox(s.QWidget, 0, S1)
	s.SetValue(value)
	s.edit.SetFixedWidth(150)
	clear := qt.NewQToolButton2()
	Name(clear.QObject, "kitClear")
	clear.SetText("✕")
	clear.SetToolTip("Disable this shortcut")
	clear.SetFixedSize2(22, 22)
	pointer(clear.QWidget)
	clear.OnClicked(func() {
		s.edit.Clear()
		s.changed()
	})
	l.AddWidget(s.edit.QWidget)
	l.AddWidget(clear.QWidget)
	// Keep only the first key combination: recap-qt's shortcuts are single
	// chords, while QKeySequenceEdit records up to four.
	s.edit.OnKeySequenceChanged(func(seq *qt.QKeySequence) {
		if seq.Count() > 1 {
			s.edit.SetKeySequence(qt.NewQKeySequence4(*seq.OperatorSubscript(0)))
		}
	})
	s.edit.OnEditingFinished(s.changed)
	return s
}

// Value returns the recorded shortcut in portable text, "" when disabled.
func (s *ShortcutEdit) Value() string {
	return s.edit.KeySequence().ToStringWithFormat(qt.QKeySequence__PortableText)
}

// SetValue shows v without calling OnChange.
func (s *ShortcutEdit) SetValue(v string) {
	s.edit.SetKeySequence(qt.NewQKeySequence7(v, qt.QKeySequence__PortableText))
}

// OnChange calls f with the new value after the user records or clears a
// shortcut.
func (s *ShortcutEdit) OnChange(f func(string)) { s.onChange = append(s.onChange, f) }

func (s *ShortcutEdit) changed() {
	v := s.Value()
	for _, f := range s.onChange {
		f(v)
	}
}
