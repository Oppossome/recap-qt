package quickaccess

import (
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

func TestPopupKey(t *testing.T) {
	for _, tc := range []struct {
		keyval   uint
		mods     gdk.ModifierType
		menuOpen bool
		want     keyAction
	}{
		{gdk.KEY_Escape, 0, true, keyCloseMenu},
		{gdk.KEY_Escape, 0, false, keyClose},
		{gdk.KEY_c, gdk.ControlMask, false, keyCopy},
		{gdk.KEY_S, gdk.ControlMask | gdk.ShiftMask, false, keySave},
		{gdk.KEY_t, gdk.ControlMask, true, keyTrim},
		{gdk.KEY_c, 0, false, keyNone},
		{gdk.KEY_x, gdk.ControlMask, false, keyNone},
	} {
		if got := popupKey(ui.NewKey(tc.keyval, tc.mods), tc.menuOpen); got != tc.want {
			t.Errorf("popupKey(%s, %v, menu=%v) = %v, want %v",
				gdk.KeyvalName(tc.keyval), tc.mods, tc.menuOpen, got, tc.want)
		}
	}
}
