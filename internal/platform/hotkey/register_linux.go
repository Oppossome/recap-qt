package hotkey

import (
	"context"
	"os"

	"github.com/Oppossome/recap-qt/internal/platform/session"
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
	switch session.Detect(os.Getenv) {
	case session.Wayland:
		return registerPortal(ctx, bindings, onTrigger)
	case session.X11:
		return registerX11(bindings, onTrigger)
	default:
		return nil, ErrUnsupported
	}
}
