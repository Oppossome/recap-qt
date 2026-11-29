// Package hotkey parses hotkey strings and registers system-wide hotkeys
// with the platform (X11 key grabs, the Wayland GlobalShortcuts portal,
// Windows RegisterHotKey).
package hotkey

import (
	"fmt"
	"strings"
)

// Modifiers is a set of modifier keys.
type Modifiers uint8

// Modifier keys.
const (
	ModCtrl Modifiers = 1 << iota
	ModShift
	ModAlt
	ModSuper
)

var modNames = []struct {
	mod  Modifiers
	name string
}{{ModCtrl, "Ctrl"}, {ModShift, "Shift"}, {ModAlt, "Alt"}, {ModSuper, "Super"}}

var modAliases = map[string]Modifiers{
	"ctrl": ModCtrl, "control": ModCtrl,
	"shift": ModShift,
	"alt":   ModAlt, "option": ModAlt,
	"super": ModSuper, "meta": ModSuper, "win": ModSuper, "cmd": ModSuper,
}

// Named non-character keys, by canonical name.
var namedKeys = []string{
	"Print", "Space", "Return", "Escape", "Tab", "Backspace", "Delete", "Insert",
	"Home", "End", "PageUp", "PageDown", "Up", "Down", "Left", "Right", "Pause",
}

// Hotkey is a key with modifiers, e.g. Ctrl+Shift+4. The zero value means
// "no hotkey".
type Hotkey struct {
	Mods Modifiers
	// Key is the canonical key name: an uppercase letter, a digit, F1-F24,
	// or one of the named keys (Print, Space, ...).
	Key string
}

// IsZero reports whether h is unset.
func (h Hotkey) IsZero() bool { return h.Key == "" }

// String renders h canonically, e.g. "Ctrl+Shift+4".
func (h Hotkey) String() string {
	if h.IsZero() {
		return ""
	}
	var parts []string
	for _, m := range modNames {
		if h.Mods&m.mod != 0 {
			parts = append(parts, m.name)
		}
	}
	return strings.Join(append(parts, h.Key), "+")
}

// Parse reads a hotkey such as "Ctrl+Shift+4", "print" or "Super+S". The
// empty string parses to the zero Hotkey (disabled).
func Parse(s string) (Hotkey, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Hotkey{}, nil
	}
	parts := strings.Split(s, "+")
	var h Hotkey
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			return Hotkey{}, fmt.Errorf("hotkey %q: empty part", s)
		}
		if i < len(parts)-1 {
			mod, ok := modAliases[strings.ToLower(p)]
			if !ok {
				return Hotkey{}, fmt.Errorf("hotkey %q: unknown modifier %q (use Ctrl, Shift, Alt or Super)", s, p)
			}
			if h.Mods&mod != 0 {
				return Hotkey{}, fmt.Errorf("hotkey %q: modifier %q repeated", s, p)
			}
			h.Mods |= mod
			continue
		}
		key, err := canonicalKey(p)
		if err != nil {
			return Hotkey{}, fmt.Errorf("hotkey %q: %w", s, err)
		}
		h.Key = key
	}
	return h, nil
}

func canonicalKey(k string) (string, error) {
	if len(k) == 1 {
		c := k[0]
		switch {
		case c >= 'a' && c <= 'z':
			return string(c - 'a' + 'A'), nil
		case c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			return k, nil
		}
	}
	lower := strings.ToLower(k)
	for _, n := range namedKeys {
		if strings.ToLower(n) == lower {
			return n, nil
		}
	}
	if lower == "prtsc" || lower == "printscreen" || lower == "sysrq" {
		return "Print", nil
	}
	var n int
	if _, err := fmt.Sscanf(lower, "f%d", &n); err == nil && n >= 1 && n <= 24 && fmt.Sprintf("f%d", n) == lower {
		return fmt.Sprintf("F%d", n), nil
	}
	return "", fmt.Errorf("unknown key %q", k)
}
