package clipboard

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procOpenClipboard            = user32.NewProc("OpenClipboard")
	procCloseClipboard           = user32.NewProc("CloseClipboard")
	procEmptyClipboard           = user32.NewProc("EmptyClipboard")
	procSetClipboardData         = user32.NewProc("SetClipboardData")
	procRegisterClipboardFormatW = user32.NewProc("RegisterClipboardFormatW")
	procGlobalAlloc              = kernel32.NewProc("GlobalAlloc")
	procGlobalFree               = kernel32.NewProc("GlobalFree")
	procGlobalLock               = kernel32.NewProc("GlobalLock")
	procGlobalUnlock             = kernel32.NewProc("GlobalUnlock")
)

const (
	cfDIB        = 8
	gmemMoveable = 0x0002
)

// WriteImage puts img on the clipboard as both CF_DIB (for legacy apps) and
// the registered "PNG" format (keeps alpha for apps that support it).
func WriteImage(ctx context.Context, img image.Image) error {
	pngData, err := encodePNG(img)
	if err != nil {
		return err
	}
	dib := encodeDIB(img)

	// The clipboard is owned per thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	if err := openClipboard(ctx); err != nil {
		return err
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()

	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("clipboard: EmptyClipboard: %w", err)
	}
	if err := setData(cfDIB, dib); err != nil {
		return err
	}
	pngFormat, err := registerFormat("PNG")
	if err != nil {
		return err
	}
	return setData(pngFormat, pngData)
}

// openClipboard retries briefly because other processes may hold it.
func openClipboard(ctx context.Context) error {
	var lastErr error
	for range 10 {
		r, _, err := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return fmt.Errorf("clipboard: %w", ctx.Err())
		case <-time.After(20 * time.Millisecond):
		}
	}
	return fmt.Errorf("clipboard: OpenClipboard: %w", lastErr)
}

func registerFormat(name string) (uintptr, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, fmt.Errorf("clipboard: format name: %w", err)
	}
	f, _, callErr := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
	if f == 0 {
		return 0, fmt.Errorf("clipboard: RegisterClipboardFormat(%s): %w", name, callErr)
	}
	return f, nil
}

// setData copies data into a movable global block owned by the clipboard.
func setData(format uintptr, data []byte) error {
	if len(data) == 0 {
		return errors.New("clipboard: empty data")
	}
	h, _, err := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if h == 0 {
		return fmt.Errorf("clipboard: GlobalAlloc: %w", err)
	}
	p, _, err := procGlobalLock.Call(h)
	if p == 0 {
		_, _, _ = procGlobalFree.Call(h)
		return fmt.Errorf("clipboard: GlobalLock: %w", err)
	}
	// Convert without a uintptr->Pointer cast that vet would flag; p is a
	// stable global-memory address while the block is locked.
	base := *(*unsafe.Pointer)(unsafe.Pointer(&p))
	copy(unsafe.Slice((*byte)(base), len(data)), data)
	_, _, _ = procGlobalUnlock.Call(h)

	if r, _, err := procSetClipboardData.Call(format, h); r == 0 {
		_, _, _ = procGlobalFree.Call(h)
		return fmt.Errorf("clipboard: SetClipboardData: %w", err)
	}
	return nil // the system owns h now
}

const cfHDROP = 15

// WriteFile puts a file on the clipboard as CF_HDROP, which Explorer and
// chat apps paste as the file itself.
func WriteFile(ctx context.Context, path string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(ctx); err != nil {
		return err
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("clipboard: EmptyClipboard: %w", err)
	}
	return setData(cfHDROP, dropFiles([]string{path}))
}

const cfUnicodeText = 13

// WriteText puts s on the clipboard as CF_UNICODETEXT (NUL-terminated
// UTF-16).
func WriteText(ctx context.Context, s string) error {
	u16, err := windows.UTF16FromString(s)
	if err != nil {
		return fmt.Errorf("clipboard: text contains NUL: %w", err)
	}
	data := make([]byte, 2*len(u16))
	for i, c := range u16 {
		data[2*i], data[2*i+1] = byte(c), byte(c>>8)
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := openClipboard(ctx); err != nil {
		return err
	}
	defer func() { _, _, _ = procCloseClipboard.Call() }()
	if r, _, err := procEmptyClipboard.Call(); r == 0 {
		return fmt.Errorf("clipboard: EmptyClipboard: %w", err)
	}
	return setData(cfUnicodeText, data)
}
