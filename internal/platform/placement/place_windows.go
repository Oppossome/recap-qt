package placement

import (
	"errors"
	"fmt"
	"image"
	"unsafe"

	"gioui.org/app"
	"golang.org/x/sys/windows"
)

// ErrCompositorPlaced is never returned on Windows; it exists so callers can
// use the same error checks on every platform.
var ErrCompositorPlaced = errors.New("window placement is controlled by the compositor")

var (
	user32                = windows.NewLazySystemDLL("user32.dll")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procMonitorFromPoint  = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW   = user32.NewProc("GetMonitorInfoW")
	procGetWindowRect     = user32.NewProc("GetWindowRect")
	procSetWindowPos      = user32.NewProc("SetWindowPos")
	procGetWindowLongPtrW = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW = user32.NewProc("SetWindowLongPtrW")
)

const (
	monitorDefaultToNearest = 2
	hwndTopmost             = ^uintptr(0) // (HWND)-1
	swpNoSize               = 0x0001
	swpNoActivate           = 0x0010
	swpFrameChanged         = 0x0020
	gwlExStyle              = ^uintptr(19) // -20
	wsExToolWindow          = 0x00000080
	wsExNoActivate          = 0x08000000
	wsExTopmost             = 0x00000008
)

type point struct{ X, Y int32 }

type rect struct{ Left, Top, Right, Bottom int32 }

type monitorInfo struct {
	CbSize    uint32
	RcMonitor rect
	RcWork    rect
	DwFlags   uint32
}

// PlacePopup moves a popup to the bottom-left of the work area of the
// monitor under the cursor, makes it topmost, keeps it out of the taskbar
// and stops it from taking focus.
func PlacePopup(ev app.ViewEvent, slot int, scale float32) error {
	return Place(ev, PopupPosition(slot, scale))
}

// Place moves a window to position on the monitor under the pointer and keeps
// it above other windows.
func Place(ev app.ViewEvent, position Position) error {
	e, ok := ev.(app.Win32ViewEvent)
	if !ok || e.HWND == 0 {
		return fmt.Errorf("unsupported view event %T", ev)
	}
	hwnd := e.HWND

	var cursor point
	if r, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&cursor))); r == 0 {
		return fmt.Errorf("GetCursorPos: %w", err)
	}
	// POINT is passed by value; on amd64/arm64 it fits in one register.
	packed := uintptr(uint32(cursor.X)) | uintptr(uint32(cursor.Y))<<32
	monitor, _, _ := procMonitorFromPoint.Call(packed, monitorDefaultToNearest)
	info := monitorInfo{CbSize: uint32(unsafe.Sizeof(monitorInfo{}))}
	if r, _, err := procGetMonitorInfoW.Call(monitor, uintptr(unsafe.Pointer(&info))); r == 0 {
		return fmt.Errorf("GetMonitorInfoW: %w", err)
	}
	var wr rect
	if r, _, err := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr))); r == 0 {
		return fmt.Errorf("GetWindowRect: %w", err)
	}

	style, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	_, _, _ = procSetWindowLongPtrW.Call(hwnd, gwlExStyle, style|wsExToolWindow|wsExNoActivate|wsExTopmost)

	work := image.Rect(int(info.RcWork.Left), int(info.RcWork.Top), int(info.RcWork.Right), int(info.RcWork.Bottom))
	size := image.Pt(int(wr.Right-wr.Left), int(wr.Bottom-wr.Top))
	pos := position(work, size)
	if r, _, err := procSetWindowPos.Call(hwnd, hwndTopmost, uintptr(pos.X), uintptr(pos.Y), 0, 0,
		swpNoSize|swpNoActivate|swpFrameChanged); r == 0 {
		return fmt.Errorf("SetWindowPos: %w", err)
	}
	return nil
}
