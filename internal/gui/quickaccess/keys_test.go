package quickaccess

import (
	"testing"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

func TestPopupKey(t *testing.T) {
	ctrl, shift, alt := qt.ControlModifier, qt.ShiftModifier, qt.AltModifier
	for _, tc := range []struct {
		code qt.Key
		mods qt.KeyboardModifier
		want keyAction
	}{
		{qt.Key_Escape, 0, keyClose},
		{qt.Key_Escape, ctrl, keyNone},
		{qt.Key_C, ctrl, keyCopy},
		{qt.Key_C, ctrl | shift, keyOCR},
		{qt.Key_S, ctrl, keySave},
		{qt.Key_S, ctrl | shift, keyNone},
		{qt.Key_T, ctrl, keyTrim},
		{qt.Key_E, ctrl, keyEdit},
		{qt.Key_P, ctrl, keyNone},
		{qt.Key_G, ctrl, keyGIF},
		{qt.Key_C, ctrl | alt, keyNone},
		{qt.Key_C, 0, keyNone},
		{qt.Key_X, ctrl, keyNone},
	} {
		if got := popupKey(ui.NewKey(tc.code, tc.mods)); got != tc.want {
			t.Errorf("popupKey(%#x, %#x) = %v, want %v", int(tc.code), int(tc.mods), got, tc.want)
		}
	}
}
