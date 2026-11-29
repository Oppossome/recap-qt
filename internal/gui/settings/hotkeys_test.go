package settings

import "testing"

func TestQtShortcutRoundTrip(t *testing.T) {
	for _, s := range []string{"", "Print", "Shift+Print", "Ctrl+Shift+4", "Super+S"} {
		if got := fromQtShortcut(toQtShortcut(s)); got != s {
			t.Errorf("round trip of %q = %q", s, got)
		}
	}
	if got := toQtShortcut("Super+S"); got != "Meta+S" {
		t.Errorf("toQtShortcut(Super+S) = %q, want Meta+S", got)
	}
}

func TestShortcutProblems(t *testing.T) {
	got := shortcutProblems([]string{"Print", "Shift+Print", "print", "", "Ctrl+Nope"})
	if got[2] != "Also used by Capture area" {
		t.Errorf("duplicate: %q", got[2])
	}
	if _, ok := got[3]; ok {
		t.Errorf("an empty hotkey (disabled) is a problem: %q", got[3])
	}
	if got[4] == "" {
		t.Error("an unknown key is not reported")
	}
	if _, ok := got[0]; ok {
		t.Errorf("the first use is reported: %q", got[0])
	}
}
