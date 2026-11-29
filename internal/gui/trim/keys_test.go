package trim

import (
	"testing"

	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

func TestTrimKey(t *testing.T) {
	for _, tc := range []struct {
		keyval uint
		mods   gdk.ModifierType
		want   keyCommand
	}{
		{gdk.KEY_space, 0, keyTogglePlay},
		{gdk.KEY_Left, 0, keyStepBack},
		{gdk.KEY_Left, gdk.ShiftMask, keyStepBack},
		{gdk.KEY_Right, gdk.ShiftMask, keyStepForward},
		{gdk.KEY_i, 0, keySetIn},
		{gdk.KEY_I, gdk.ShiftMask, keySetIn},
		{gdk.KEY_o, 0, keySetOut},
		{gdk.KEY_Return, 0, keySave},
		{gdk.KEY_KP_Enter, 0, keySave},
		{gdk.KEY_Escape, 0, keyCancel},
		{gdk.KEY_i, gdk.ControlMask, keyNone},
		{gdk.KEY_x, 0, keyNone},
	} {
		if got := trimKey(ui.NewKey(tc.keyval, tc.mods)); got != tc.want {
			t.Errorf("trimKey(%s, %v) = %v, want %v", gdk.KeyvalName(tc.keyval), tc.mods, got, tc.want)
		}
	}
}
