package ui

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var procSetAppID = windows.NewLazySystemDLL("shell32.dll").NewProc("SetCurrentProcessExplicitAppUserModelID")

// setAppUserModelID groups recap-qt's taskbar entries and notifications
// under id instead of the executable path.
func setAppUserModelID(id string) error {
	p, err := windows.UTF16PtrFromString(id)
	if err != nil {
		return fmt.Errorf("encode AppUserModelID: %w", err)
	}
	if hr, _, _ := procSetAppID.Call(uintptr(unsafe.Pointer(p))); hr != 0 {
		return fmt.Errorf("SetCurrentProcessExplicitAppUserModelID: HRESULT %#x", hr)
	}
	return nil
}
