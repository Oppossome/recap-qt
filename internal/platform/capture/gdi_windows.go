package capture

import (
	"context"
	"errors"
	"fmt"
	"image"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi = windows.NewLazySystemDLL("dwmapi.dll")

	procSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	procEnumDisplayMonitors           = user32.NewProc("EnumDisplayMonitors")
	procGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	procGetDC                         = user32.NewProc("GetDC")
	procReleaseDC                     = user32.NewProc("ReleaseDC")
	procEnumWindows                   = user32.NewProc("EnumWindows")
	procIsWindowVisible               = user32.NewProc("IsWindowVisible")
	procIsIconic                      = user32.NewProc("IsIconic")
	procGetWindowTextW                = user32.NewProc("GetWindowTextW")
	procGetClassNameW                 = user32.NewProc("GetClassNameW")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procDeleteDC               = gdi32.NewProc("DeleteDC")

	procDwmGetWindowAttribute = dwmapi.NewProc("DwmGetWindowAttribute")
)

const (
	dpiAwarenessPerMonitorV2 = ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 (-4)
	srcCopy                  = 0x00CC0020
	captureBlt               = 0x40000000
	biRGB                    = 0
	dibRGBColors             = 0
	dwmwaExtendedFrameBounds = 9
	dwmwaCloaked             = 14
)

type rect struct{ Left, Top, Right, Bottom int32 }

func (r rect) image() image.Rectangle {
	return image.Rect(int(r.Left), int(r.Top), int(r.Right), int(r.Bottom))
}

type monitorInfoEx struct {
	CbSize    uint32
	RcMonitor rect
	RcWork    rect
	DwFlags   uint32
	SzDevice  [32]uint16
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

var dpiOnce sync.Once

// enableDPIAwareness makes GDI report physical pixels on every monitor.
// It must run before any window is created; failure means the process
// already has an awareness context (e.g. set by the manifest or Gio).
func enableDPIAwareness() {
	dpiOnce.Do(func() {
		if procSetProcessDpiAwarenessContext.Find() == nil {
			_, _, _ = procSetProcessDpiAwarenessContext.Call(dpiAwarenessPerMonitorV2)
		}
	})
}

// gdiCapturer grabs monitors with BitBlt from the desktop DC.
type gdiCapturer struct{}

func newGDICapturer() *gdiCapturer {
	enableDPIAwareness()
	return &gdiCapturer{}
}

func (g *gdiCapturer) Name() string { return "gdi" }

func (g *gdiCapturer) Close() error { return nil }

func (g *gdiCapturer) CaptureScreens(context.Context) ([]Shot, error) {
	monitors, err := enumMonitors()
	if err != nil {
		return nil, err
	}
	shots := make([]Shot, 0, len(monitors))
	for _, m := range monitors {
		img, err := bitBlt(m.bounds)
		if err != nil {
			return nil, fmt.Errorf("capture %s: %w", m.name, err)
		}
		shots = append(shots, Shot{Name: m.name, Bounds: m.bounds, Image: img})
	}
	return shots, nil
}

type winMonitor struct {
	name   string
	bounds image.Rectangle
}

var (
	enumMu       sync.Mutex
	enumMonitorH []uintptr
	// Callbacks are a scarce resource; create each exactly once.
	monitorEnumCallback = windows.NewCallback(func(hMonitor, _, _, _ uintptr) uintptr {
		enumMonitorH = append(enumMonitorH, hMonitor)
		return 1
	})
)

func enumMonitors() ([]winMonitor, error) {
	enumMu.Lock()
	enumMonitorH = enumMonitorH[:0]
	ok, _, callErr := procEnumDisplayMonitors.Call(0, 0, monitorEnumCallback, 0)
	handles := append([]uintptr(nil), enumMonitorH...)
	enumMu.Unlock()
	if ok == 0 {
		return nil, fmt.Errorf("EnumDisplayMonitors: %w", callErr)
	}

	monitors := make([]winMonitor, 0, len(handles))
	for _, h := range handles {
		info := monitorInfoEx{CbSize: uint32(unsafe.Sizeof(monitorInfoEx{}))}
		if r, _, err := procGetMonitorInfoW.Call(h, uintptr(unsafe.Pointer(&info))); r == 0 {
			return nil, fmt.Errorf("GetMonitorInfoW: %w", err)
		}
		monitors = append(monitors, winMonitor{
			name:   windows.UTF16ToString(info.SzDevice[:]),
			bounds: info.RcMonitor.image(),
		})
	}
	if len(monitors) == 0 {
		return nil, errors.New("no monitors found")
	}
	return monitors, nil
}

func bitBlt(r image.Rectangle) (*image.RGBA, error) {
	w, h := r.Dx(), r.Dy()
	screenDC, _, err := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("GetDC: %w", err)
	}
	defer func() { _, _, _ = procReleaseDC.Call(0, screenDC) }()

	memDC, _, err := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC: %w", err)
	}
	defer func() { _, _, _ = procDeleteDC.Call(memDC) }()

	bitmap, _, err := procCreateCompatibleBitmap.Call(screenDC, uintptr(w), uintptr(h))
	if bitmap == 0 {
		return nil, fmt.Errorf("CreateCompatibleBitmap: %w", err)
	}
	defer func() { _, _, _ = procDeleteObject.Call(bitmap) }()

	old, _, _ := procSelectObject.Call(memDC, bitmap)
	defer func() { _, _, _ = procSelectObject.Call(memDC, old) }()

	if ok, _, err := procBitBlt.Call(memDC, 0, 0, uintptr(w), uintptr(h), screenDC,
		uintptr(r.Min.X), uintptr(r.Min.Y), srcCopy|captureBlt); ok == 0 {
		return nil, fmt.Errorf("BitBlt: %w", err)
	}

	header := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h), // negative: top-down rows
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: biRGB,
	}
	buf := make([]byte, w*h*4)
	if lines, _, err := procGetDIBits.Call(memDC, bitmap, 0, uintptr(h),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&header)), dibRGBColors); lines == 0 {
		return nil, fmt.Errorf("GetDIBits: %w", err)
	}
	return bgraToRGBA(buf, w, h), nil
}

// bgraToRGBA converts GDI's BGRx rows into opaque RGBA.
func bgraToRGBA(buf []byte, w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h*4; i += 4 {
		img.Pix[i] = buf[i+2]
		img.Pix[i+1] = buf[i+1]
		img.Pix[i+2] = buf[i]
		img.Pix[i+3] = 255
	}
	return img
}

var (
	windowEnumHandles  []windows.HWND
	windowEnumCallback = windows.NewCallback(func(hwnd, _ uintptr) uintptr {
		windowEnumHandles = append(windowEnumHandles, windows.HWND(hwnd))
		return 1
	})
)

// Windows lists visible, non-minimized, non-cloaked top-level windows,
// topmost first (EnumWindows already enumerates in Z order).
func (g *gdiCapturer) Windows(context.Context) ([]Window, error) {
	enumMu.Lock()
	windowEnumHandles = windowEnumHandles[:0]
	ok, _, callErr := procEnumWindows.Call(windowEnumCallback, 0)
	handles := append([]windows.HWND(nil), windowEnumHandles...)
	enumMu.Unlock()
	if ok == 0 {
		return nil, fmt.Errorf("EnumWindows: %w", callErr)
	}

	result := make([]Window, 0, len(handles))
	for _, hwnd := range handles {
		w, ok := describeWindow(hwnd)
		if ok {
			result = append(result, w)
		}
	}
	return result, nil
}

func describeWindow(hwnd windows.HWND) (Window, bool) {
	if v, _, _ := procIsWindowVisible.Call(uintptr(hwnd)); v == 0 {
		return Window{}, false
	}
	if v, _, _ := procIsIconic.Call(uintptr(hwnd)); v != 0 {
		return Window{}, false
	}
	var cloaked uint32
	if hr, _, _ := procDwmGetWindowAttribute.Call(uintptr(hwnd), dwmwaCloaked,
		uintptr(unsafe.Pointer(&cloaked)), unsafe.Sizeof(cloaked)); hr == 0 && cloaked != 0 {
		return Window{}, false
	}
	var bounds rect
	if hr, _, _ := procDwmGetWindowAttribute.Call(uintptr(hwnd), dwmwaExtendedFrameBounds,
		uintptr(unsafe.Pointer(&bounds)), unsafe.Sizeof(bounds)); hr != 0 {
		return Window{}, false
	}
	title := windowString(procGetWindowTextW, hwnd)
	if title == "" || bounds.image().Empty() {
		return Window{}, false
	}
	return Window{
		ID:     uint64(hwnd),
		Title:  title,
		AppID:  windowString(procGetClassNameW, hwnd),
		Bounds: bounds.image(),
	}, true
}

func windowString(proc *windows.LazyProc, hwnd windows.HWND) string {
	var buf [512]uint16
	n, _, _ := proc.Call(uintptr(hwnd), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	return windows.UTF16ToString(buf[:n])
}
