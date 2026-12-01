package hotkey

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/godbus/dbus/v5"

	"github.com/Oppossome/recap-qt/internal/platform/portal"
)

const shortcutsIface = "org.freedesktop.portal.GlobalShortcuts"

// portalKeyNames maps canonical key names to XKB keysym names used by the
// shortcuts specification.
var portalKeyNames = map[string]string{
	"Print": "Print", "Space": "space", "Return": "Return", "Escape": "Escape",
	"Tab": "Tab", "Backspace": "BackSpace", "Delete": "Delete", "Insert": "Insert",
	"Home": "Home", "End": "End", "PageUp": "Page_Up", "PageDown": "Page_Down",
	"Up": "Up", "Down": "Down", "Left": "Left", "Right": "Right", "Pause": "Pause",
}

// portalTrigger formats h for the portal's preferred_trigger, e.g.
// "CTRL+SHIFT+4" or "LOGO+Print".
func portalTrigger(h Hotkey) string {
	var parts []string
	for _, m := range []struct {
		mod  Modifiers
		name string
	}{{ModCtrl, "CTRL"}, {ModAlt, "ALT"}, {ModShift, "SHIFT"}, {ModSuper, "LOGO"}} {
		if h.Mods&m.mod != 0 {
			parts = append(parts, m.name)
		}
	}
	key := h.Key
	if name, ok := portalKeyNames[key]; ok {
		key = name
	} else if len(key) == 1 && key[0] >= 'A' && key[0] <= 'Z' {
		key = strings.ToLower(key)
	}
	return strings.Join(append(parts, key), "+")
}

type portalManager struct {
	conn    *dbus.Conn
	session dbus.ObjectPath
	signals chan *dbus.Signal
	once    sync.Once
}

// registerPortal binds shortcuts through xdg-desktop-portal. The desktop
// may ask the user to confirm or change the keys.
func registerPortal(ctx context.Context, bindings []Binding, onTrigger func(id string)) (Manager, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect to session bus: %w", err)
	}
	if _, err := portal.Object(conn).GetProperty(shortcutsIface + ".version"); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("%w (the desktop portal has no GlobalShortcuts interface)", ErrUnsupported)
	}
	m := &portalManager{conn: conn, signals: make(chan *dbus.Signal, 16)}
	if err := m.bind(ctx, bindings); err != nil {
		_ = m.Close()
		return nil, err
	}
	go m.loop(onTrigger)
	return m, nil
}

func (m *portalManager) bind(ctx context.Context, bindings []Binding) error {
	token, err := portal.NewToken()
	if err != nil {
		return err
	}
	res, err := portal.Call(ctx, m.conn, shortcutsIface+".CreateSession",
		map[string]dbus.Variant{"session_handle_token": dbus.MakeVariant(token)})
	if err != nil {
		return fmt.Errorf("create shortcuts session: %w", err)
	}
	switch h := res["session_handle"].Value().(type) {
	case string:
		m.session = dbus.ObjectPath(h)
	case dbus.ObjectPath:
		m.session = h
	default:
		return fmt.Errorf("create shortcuts session: unexpected session handle %T", h)
	}

	if err := m.conn.AddMatchSignal(dbus.WithMatchInterface(shortcutsIface), dbus.WithMatchMember("Activated")); err != nil {
		return fmt.Errorf("subscribe to shortcuts: %w", err)
	}
	m.conn.Signal(m.signals)

	type shortcut struct {
		ID      string
		Options map[string]dbus.Variant
	}
	shortcuts := make([]shortcut, 0, len(bindings))
	for _, b := range bindings {
		shortcuts = append(shortcuts, shortcut{ID: b.ID, Options: map[string]dbus.Variant{
			"description":       dbus.MakeVariant(b.Description),
			"preferred_trigger": dbus.MakeVariant(portalTrigger(b.Key)),
		}})
	}
	if _, err := portal.Call(ctx, m.conn, shortcutsIface+".BindShortcuts", nil, m.session, shortcuts, ""); err != nil {
		return fmt.Errorf("bind shortcuts: %w", err)
	}
	return nil
}

func (m *portalManager) loop(onTrigger func(id string)) {
	for sig := range m.signals {
		if sig.Name != shortcutsIface+".Activated" || len(sig.Body) < 2 {
			continue
		}
		if session, _ := sig.Body[0].(dbus.ObjectPath); session != m.session {
			continue
		}
		if id, ok := sig.Body[1].(string); ok {
			onTrigger(id)
		}
	}
}

func (m *portalManager) Close() error {
	var err error
	m.once.Do(func() {
		if m.session != "" {
			if cerr := m.conn.Object("org.freedesktop.portal.Desktop", m.session).
				Call("org.freedesktop.portal.Session.Close", 0).Err; cerr != nil {
				slog.Warn("close shortcuts session", "err", cerr)
			}
		}
		m.conn.RemoveSignal(m.signals)
		close(m.signals)
		err = m.conn.Close()
	})
	if err != nil && !errors.Is(err, dbus.ErrClosed) {
		return fmt.Errorf("close shortcuts connection: %w", err)
	}
	return nil
}
