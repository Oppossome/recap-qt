package hotkey

import "testing"

func TestParseCanonicalises(t *testing.T) {
	cases := map[string]string{
		"Print":            "Print",
		"prtsc":            "Print",
		"shift+print":      "Shift+Print",
		"Shift + Ctrl + 4": "Ctrl+Shift+4",
		"super+s":          "Super+S",
		"Meta+Alt+f12":     "Alt+Super+F12",
		"ctrl+PageUp":      "Ctrl+PageUp",
		"":                 "",
	}
	for in, want := range cases {
		h, err := Parse(in)
		if err != nil {
			t.Errorf("Parse(%q): %v", in, err)
			continue
		}
		if got := h.String(); got != want {
			t.Errorf("Parse(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for _, in := range []string{"Ctrl+", "Hyper+A", "Ctrl+Ctrl+A", "F25", "F1x", "Ctrl+Shift", "ab"} {
		if _, err := Parse(in); err == nil {
			t.Errorf("Parse(%q): expected error", in)
		}
	}
}

func TestZero(t *testing.T) {
	h, err := Parse("  ")
	if err != nil || !h.IsZero() || h.String() != "" {
		t.Fatalf("got %+v, %v", h, err)
	}
}
