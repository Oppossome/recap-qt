package trim

import (
	"testing"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

func TestTrimKey(t *testing.T) {
	for _, tc := range []struct {
		code qt.Key
		mods qt.KeyboardModifier
		want keyCommand
	}{
		{qt.Key_Space, 0, keyTogglePlay},
		{qt.Key_Left, 0, keyStepBack},
		{qt.Key_Left, qt.ShiftModifier, keyStepBack},
		{qt.Key_Right, qt.ShiftModifier, keyStepForward},
		{qt.Key_I, 0, keySetIn},
		{qt.Key_I, qt.ShiftModifier, keySetIn},
		{qt.Key_O, 0, keySetOut},
		{qt.Key_Return, 0, keySave},
		{qt.Key_Enter, qt.KeypadModifier, keySave},
		{qt.Key_Escape, 0, keyCancel},
		{qt.Key_I, qt.ControlModifier, keyNone},
		{qt.Key_X, 0, keyNone},
	} {
		if got := trimKey(ui.NewKey(tc.code, tc.mods)); got != tc.want {
			t.Errorf("trimKey(%#x, %#x) = %v, want %v", int(tc.code), int(tc.mods), got, tc.want)
		}
	}
}

func TestRulerStep(t *testing.T) {
	if got := rulerStep(160); got != 1 {
		t.Errorf("160px/s step = %v, want 1", got)
	}
	if got := rulerStep(10); got != 5 {
		t.Errorf("10px/s step = %v, want 5", got)
	}
}
