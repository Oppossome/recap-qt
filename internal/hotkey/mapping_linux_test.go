package hotkey

import (
	"testing"

	"github.com/jezek/xgb/xproto"
)

func mustParse(t *testing.T, s string) Hotkey {
	t.Helper()
	h, err := Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestKeysym(t *testing.T) {
	for key, want := range map[string]xproto.Keysym{
		"A": 'a', "Z": 'z', "4": '4', "F1": 0xffbe, "F12": 0xffc9, "Print": 0xff61, "PageUp": 0xff55,
	} {
		if got, err := keysym(key); err != nil || got != want {
			t.Errorf("keysym(%q) = %#x, %v; want %#x", key, got, err, want)
		}
	}
	if _, err := keysym("Nope"); err == nil {
		t.Error("unknown key: expected error")
	}
}

func TestX11Modifiers(t *testing.T) {
	h := mustParse(t, "Ctrl+Shift+Alt+Super+A")
	want := uint16(xproto.ModMaskControl | xproto.ModMaskShift | xproto.ModMask1 | xproto.ModMask4)
	if got := x11Modifiers(h.Mods); got != want {
		t.Fatalf("got %#x, want %#x", got, want)
	}
}

func TestPortalTrigger(t *testing.T) {
	for in, want := range map[string]string{
		"Print":            "Print",
		"Shift+Print":      "SHIFT+Print",
		"Ctrl+Shift+4":     "CTRL+SHIFT+4",
		"Super+S":          "LOGO+s",
		"Alt+PageDown":     "ALT+Page_Down",
		"Ctrl+Super+Space": "CTRL+LOGO+space",
	} {
		if got := portalTrigger(mustParse(t, in)); got != want {
			t.Errorf("portalTrigger(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEnabledSkipsUnset(t *testing.T) {
	bs := enabled([]Binding{{ID: "a", Key: mustParse(t, "Print")}, {ID: "b"}})
	if len(bs) != 1 || bs[0].ID != "a" {
		t.Fatalf("got %+v", bs)
	}
}
