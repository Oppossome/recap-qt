package hotkey

import "testing"

func TestVirtualKey(t *testing.T) {
	for key, want := range map[string]uint32{"A": 'A', "7": '7', "F1": 0x70, "F24": 0x87, "Print": 0x2C} {
		if got, err := virtualKey(key); err != nil || got != want {
			t.Errorf("virtualKey(%q) = %#x, %v; want %#x", key, got, err, want)
		}
	}
	h, _ := Parse("Ctrl+Shift+4")
	if got := winModifiers(h.Mods); got != modControl|modShift|modNoRepeat {
		t.Errorf("modifiers = %#x", got)
	}
}
