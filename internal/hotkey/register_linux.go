package hotkey

import (
	"context"
	"os"
	"strings"
)

// Register makes the bindings system-wide, calling onTrigger(id) (on
// another goroutine) when one is pressed. Unset hotkeys are skipped. The
// returned Manager is non-nil whenever some hotkeys are active, even if the
// error reports others that could not be registered.
func Register(ctx context.Context, bindings []Binding, onTrigger func(id string)) (Manager, error) {
	bindings = enabled(bindings)
	if len(bindings) == 0 {
		return noop{}, nil
	}
	session := strings.ToLower(os.Getenv("XDG_SESSION_TYPE"))
	switch {
	case session == "wayland" || (session == "" && os.Getenv("WAYLAND_DISPLAY") != ""):
		return registerPortal(ctx, bindings, onTrigger)
	case session == "x11" || os.Getenv("DISPLAY") != "":
		return registerX11(bindings, onTrigger)
	default:
		return nil, ErrUnsupported
	}
}
