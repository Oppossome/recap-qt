package quickaccess

import (
	"testing"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

func TestPopupKey(t *testing.T) {
	for _, tc := range []struct {
		code     qt.Key
		mods     qt.KeyboardModifier
		menuOpen bool
		want     keyAction
	}{
		{qt.Key_Escape, 0, true, keyCloseMenu},
		{qt.Key_Escape, 0, false, keyClose},
		{qt.Key_C, qt.ControlModifier, false, keyCopy},
		{qt.Key_S, qt.ControlModifier | qt.ShiftModifier, false, keySave},
		{qt.Key_T, qt.ControlModifier, true, keyTrim},
		{qt.Key_C, 0, false, keyNone},
		{qt.Key_X, qt.ControlModifier, false, keyNone},
	} {
		if got := popupKey(ui.NewKey(tc.code, tc.mods), tc.menuOpen); got != tc.want {
			t.Errorf("popupKey(%#x, %#x, menu=%v) = %v, want %v", int(tc.code), int(tc.mods), tc.menuOpen, got, tc.want)
		}
	}
}
