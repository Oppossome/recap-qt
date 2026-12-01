package hotkey

import "errors"

// Binding is a global shortcut to register.
type Binding struct {
	// ID is reported to the trigger callback.
	ID string
	// Description is shown by desktops that list shortcuts (Wayland portal).
	Description string
	Key         Hotkey
}

// ErrUnsupported means global hotkeys are not available in this session.
// Users can still bind recap-qt commands in their desktop's shortcut settings.
var ErrUnsupported = errors.New("global hotkeys are not available in this session; bind \"recap-qt capture area\" in your desktop's keyboard shortcut settings instead")

// Manager holds registered hotkeys; Close unregisters them.
type Manager interface {
	Close() error
}

// noop is the Manager returned when nothing was registered.
type noop struct{}

func (noop) Close() error { return nil }

// enabled filters out unset hotkeys.
func enabled(bindings []Binding) []Binding {
	var out []Binding
	for _, b := range bindings {
		if !b.Key.IsZero() {
			out = append(out, b)
		}
	}
	return out
}
