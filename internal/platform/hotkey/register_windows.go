package hotkey

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32                 = windows.NewLazySystemDLL("user32.dll")
	procRegisterHotKey     = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey   = user32.NewProc("UnregisterHotKey")
	procGetMessageW        = user32.NewProc("GetMessageW")
	procPostThreadMessageW = user32.NewProc("PostThreadMessageW")
)

const (
	wmHotkey    = 0x0312
	wmQuit      = 0x0012
	modAlt      = 0x0001
	modControl  = 0x0002
	modShift    = 0x0004
	modWin      = 0x0008
	modNoRepeat = 0x4000
)

var namedVKs = map[string]uint32{
	"Print": 0x2C, "Space": 0x20, "Return": 0x0D, "Escape": 0x1B, "Tab": 0x09,
	"Backspace": 0x08, "Delete": 0x2E, "Insert": 0x2D, "Home": 0x24, "End": 0x23,
	"PageUp": 0x21, "PageDown": 0x22, "Left": 0x25, "Up": 0x26, "Right": 0x27,
	"Down": 0x28, "Pause": 0x13,
}

// virtualKey returns the Windows virtual-key code for a canonical key name.
func virtualKey(key string) (uint32, error) {
	if vk, ok := namedVKs[key]; ok {
		return vk, nil
	}
	if len(key) == 1 && ((key[0] >= 'A' && key[0] <= 'Z') || (key[0] >= '0' && key[0] <= '9')) {
		return uint32(key[0]), nil
	}
	var n int
	if _, err := fmt.Sscanf(key, "F%d", &n); err == nil && n >= 1 && n <= 24 {
		return uint32(0x70 + n - 1), nil
	}
	return 0, fmt.Errorf("no virtual-key code for key %q", key)
}

func winModifiers(m Modifiers) uint32 {
	mods := uint32(modNoRepeat)
	if m&ModAlt != 0 {
		mods |= modAlt
	}
	if m&ModCtrl != 0 {
		mods |= modControl
	}
	if m&ModShift != 0 {
		mods |= modShift
	}
	if m&ModSuper != 0 {
		mods |= modWin
	}
	return mods
}

type msg struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type winManager struct {
	threadID uint32
	done     chan struct{}
	once     sync.Once
}

// Register makes the bindings system-wide via RegisterHotKey on a dedicated
// thread that runs a message loop.
func Register(_ context.Context, bindings []Binding, onTrigger func(id string)) (Manager, error) {
	bindings = enabled(bindings)
	if len(bindings) == 0 {
		return noop{}, nil
	}
	m := &winManager{done: make(chan struct{})}
	started := make(chan error, 1)
	go m.run(bindings, onTrigger, started)
	return m, <-started
}

func (m *winManager) run(bindings []Binding, onTrigger func(id string), started chan<- error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	defer close(m.done)
	m.threadID = windows.GetCurrentThreadId()

	var errs []error
	ids := map[uintptr]string{}
	for i, b := range bindings {
		vk, err := virtualKey(b.Key.Key)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		id := uintptr(i + 1)
		if r, _, err := procRegisterHotKey.Call(0, id, uintptr(winModifiers(b.Key.Mods)), uintptr(vk)); r == 0 {
			errs = append(errs, fmt.Errorf("%s: %w (already used by another application?)", b.Key, err))
			continue
		}
		ids[id] = b.ID
	}
	started <- errors.Join(errs...)

	var m2 msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m2)), 0, 0, 0)
		if int32(r) <= 0 { // WM_QUIT or error
			break
		}
		if m2.message == wmHotkey {
			if id, ok := ids[m2.wParam]; ok {
				go onTrigger(id)
			}
		}
	}
	for id := range ids {
		_, _, _ = procUnregisterHotKey.Call(0, id)
	}
}

func (m *winManager) Close() error {
	m.once.Do(func() {
		_, _, _ = procPostThreadMessageW.Call(uintptr(m.threadID), wmQuit, 0, 0)
		<-m.done
	})
	return nil
}
