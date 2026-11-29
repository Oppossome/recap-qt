// Package tray shows goshot's system tray icon and menu.
package tray

import (
	"log/slog"
	"runtime"
	"sync"

	"fyne.io/systray"
)

// Menu holds the actions behind the tray menu items.
type Menu struct {
	CaptureArea   func()
	CaptureScreen func()
	RecordArea    func()
	RecordScreen  func()
	CaptureText   func()
	CloseAllPins  func()
	StopRecording func()
	OpenFolder    func()
	Settings      func()
	Quit          func()
}

// Start shows the tray icon and returns a function that removes it. The
// tray runs its own event loop on a dedicated OS thread (Windows delivers
// window messages only to the thread that created the window).
func Start(m Menu) (stop func()) {
	var once sync.Once
	go func() {
		runtime.LockOSThread()
		systray.Run(func() { onReady(m) }, nil)
	}()
	return func() {
		once.Do(func() {
			systray.Quit()
		})
	}
}

func onReady(m Menu) {
	if icon, err := platformIcon(); err != nil {
		slog.Warn("tray icon unavailable", "err", err)
	} else {
		systray.SetIcon(icon)
	}
	systray.SetTitle("goshot")
	systray.SetTooltip("goshot")

	items := []struct {
		title, tip string
		action     func()
		separator  bool
	}{
		{title: "Capture Area", tip: "Select an area or window to capture", action: m.CaptureArea},
		{title: "Capture Screen", tip: "Capture all screens", action: m.CaptureScreen},
		{title: "Capture Text", tip: "Select an area and copy its text", action: m.CaptureText},
		{separator: true},
		{title: "Record Area", tip: "Select an area to record", action: m.RecordArea},
		{title: "Record Screen", tip: "Record all screens", action: m.RecordScreen},
		{title: "Stop Recording", tip: "Stop and save the current recording", action: m.StopRecording},
		{separator: true},
		{title: "Close All Pins", tip: "Close every pinned capture", action: m.CloseAllPins},
		{separator: true},
		{title: "Open Screenshots Folder", action: m.OpenFolder},
		{title: "Settings…", action: m.Settings},
		{separator: true},
		{title: "Quit goshot", action: m.Quit},
	}
	for _, it := range items {
		if it.separator {
			systray.AddSeparator()
			continue
		}
		item := systray.AddMenuItem(it.title, it.tip)
		if it.action == nil {
			item.Disable()
			continue
		}
		go func() {
			for range item.ClickedCh {
				it.action()
			}
		}()
	}
}
