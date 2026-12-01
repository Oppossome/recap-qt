package console

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// attachParentProcess is ATTACH_PARENT_PROCESS ((DWORD)-1).
const attachParentProcess = ^uintptr(0)

var procAttachConsole = windows.NewLazySystemDLL("kernel32.dll").NewProc("AttachConsole")

// AttachParent attaches to the parent process's console, if it has one, and
// points os.Stdout and os.Stderr at it. Streams the parent redirected (to a
// file or pipe) are kept. Release builds use -H windowsgui, so without this
// `recap-qt capture screen` run from a terminal would print nothing.
func AttachParent() error {
	if valid(windows.STD_OUTPUT_HANDLE) && valid(windows.STD_ERROR_HANDLE) {
		return nil // already connected, e.g. redirected or a console build
	}
	if r, _, err := procAttachConsole.Call(attachParentProcess); r == 0 {
		if errors.Is(err, windows.ERROR_INVALID_HANDLE) {
			return nil // started from Explorer or a shortcut: no console
		}
		return fmt.Errorf("attach to parent console: %w", err)
	}
	out, err := os.OpenFile("CONOUT$", os.O_WRONLY, 0)
	if err != nil {
		return fmt.Errorf("open console output: %w", err)
	}
	if !valid(windows.STD_OUTPUT_HANDLE) {
		os.Stdout = out
	}
	if !valid(windows.STD_ERROR_HANDLE) {
		os.Stderr = out
	}
	return nil
}

func valid(std uint32) bool {
	h, err := windows.GetStdHandle(std)
	return err == nil && h != 0 && h != windows.InvalidHandle
}
