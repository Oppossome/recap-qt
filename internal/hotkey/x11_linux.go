package hotkey

import (
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// X11 keysyms for the named keys.
var namedKeysyms = map[string]xproto.Keysym{
	"Print": 0xff61, "Space": 0x0020, "Return": 0xff0d, "Escape": 0xff1b,
	"Tab": 0xff09, "Backspace": 0xff08, "Delete": 0xffff, "Insert": 0xff63,
	"Home": 0xff50, "End": 0xff57, "PageUp": 0xff55, "PageDown": 0xff56,
	"Up": 0xff52, "Down": 0xff54, "Left": 0xff51, "Right": 0xff53, "Pause": 0xff13,
}

// keysym returns the X11 keysym for a canonical key name.
func keysym(key string) (xproto.Keysym, error) {
	if ks, ok := namedKeysyms[key]; ok {
		return ks, nil
	}
	if len(key) == 1 {
		c := key[0]
		switch {
		case c >= 'A' && c <= 'Z':
			return xproto.Keysym(c - 'A' + 'a'), nil // lowercase letter keysyms
		case c >= '0' && c <= '9':
			return xproto.Keysym(c), nil
		}
	}
	var n int
	if _, err := fmt.Sscanf(key, "F%d", &n); err == nil && n >= 1 && n <= 24 {
		return xproto.Keysym(0xffbe + n - 1), nil
	}
	return 0, fmt.Errorf("no X11 keysym for key %q", key)
}

// x11Modifiers converts modifiers to an X11 modifier mask.
func x11Modifiers(m Modifiers) uint16 {
	var mask uint16
	if m&ModShift != 0 {
		mask |= xproto.ModMaskShift
	}
	if m&ModCtrl != 0 {
		mask |= xproto.ModMaskControl
	}
	if m&ModAlt != 0 {
		mask |= xproto.ModMask1
	}
	if m&ModSuper != 0 {
		mask |= xproto.ModMask4
	}
	return mask
}

// lockVariants are the extra modifiers (CapsLock, NumLock) that must not
// stop a hotkey from firing, so each grab is repeated with them.
var lockVariants = []uint16{0, xproto.ModMaskLock, xproto.ModMask2, xproto.ModMaskLock | xproto.ModMask2}

type x11Grab struct {
	code xproto.Keycode
	mods uint16
	id   string
}

type x11Manager struct {
	conn  *xgb.Conn
	root  xproto.Window
	grabs []x11Grab
	once  sync.Once
}

// registerX11 grabs each hotkey on the root window and reports presses.
// Hotkeys that another program already owns are reported in the returned
// error while the others stay registered.
func registerX11(bindings []Binding, onTrigger func(id string)) (Manager, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("connect to X server: %w", err)
	}
	m := &x11Manager{conn: conn, root: xproto.Setup(conn).DefaultScreen(conn).Root}
	codes, err := m.keycodes()
	if err != nil {
		conn.Close()
		return nil, err
	}

	var errs []error
	for _, b := range bindings {
		ks, err := keysym(b.Key.Key)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		code, ok := codes[ks]
		if !ok {
			errs = append(errs, fmt.Errorf("%s: key not on this keyboard", b.Key))
			continue
		}
		g := x11Grab{code: code, mods: x11Modifiers(b.Key.Mods), id: b.ID}
		if err := m.grab(g); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", b.Key, err))
			continue
		}
		m.grabs = append(m.grabs, g)
	}
	go m.loop(onTrigger)
	return m, errors.Join(errs...)
}

// keycodes maps keysyms to the first keycode producing them.
func (m *x11Manager) keycodes() (map[xproto.Keysym]xproto.Keycode, error) {
	setup := xproto.Setup(m.conn)
	first, last := setup.MinKeycode, setup.MaxKeycode
	reply, err := xproto.GetKeyboardMapping(m.conn, first, byte(last-first+1)).Reply()
	if err != nil {
		return nil, fmt.Errorf("read keyboard mapping: %w", err)
	}
	per := int(reply.KeysymsPerKeycode)
	codes := map[xproto.Keysym]xproto.Keycode{}
	for i := 0; i < int(last-first+1); i++ {
		for j := range per {
			ks := reply.Keysyms[i*per+j]
			if _, seen := codes[ks]; ks != 0 && !seen {
				codes[ks] = first + xproto.Keycode(i)
			}
		}
	}
	return codes, nil
}

func (m *x11Manager) grab(g x11Grab) error {
	for _, lock := range lockVariants {
		err := xproto.GrabKeyChecked(m.conn, true, m.root, g.mods|lock, g.code,
			xproto.GrabModeAsync, xproto.GrabModeAsync).Check()
		if err != nil {
			var access xproto.AccessError
			if errors.As(err, &access) {
				return errors.New("already used by another application")
			}
			return fmt.Errorf("grab key: %w", err)
		}
	}
	return nil
}

func (m *x11Manager) loop(onTrigger func(id string)) {
	const ignore = xproto.ModMaskLock | xproto.ModMask2
	for {
		ev, err := m.conn.WaitForEvent()
		if ev == nil && err == nil {
			return // connection closed
		}
		if err != nil {
			slog.Warn("x11 hotkeys: event error", "err", err)
			continue
		}
		press, ok := ev.(xproto.KeyPressEvent)
		if !ok {
			continue
		}
		state := press.State &^ ignore
		for _, g := range m.grabs {
			if g.code == press.Detail && g.mods == state&0xff {
				onTrigger(g.id)
			}
		}
	}
}

func (m *x11Manager) Close() error {
	m.once.Do(func() {
		for _, g := range m.grabs {
			for _, lock := range lockVariants {
				xproto.UngrabKey(m.conn, g.code, m.root, g.mods|lock)
			}
		}
		m.conn.Close()
	})
	return nil
}
