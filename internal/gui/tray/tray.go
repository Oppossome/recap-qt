// Package tray shows goshot's system tray icon and menu (QSystemTrayIcon:
// a StatusNotifierItem on Linux desktops, the notification area on
// Windows).
package tray

import (
	"log/slog"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// Menu holds the actions behind the tray menu items. They run on their own
// goroutines, so they may block.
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

// iconSizes are the pixmaps the tray picks from.
var iconSizes = []int{16, 22, 24, 32, 48, 64}

// Start shows the tray icon and returns a function that removes it. It
// must not be called on the main thread.
func Start(m Menu) (stop func()) {
	icon := ui.Call(func() *qt.QSystemTrayIcon {
		if !qt.QSystemTrayIcon_IsSystemTrayAvailable() {
			slog.Warn("no system tray; goshot runs without a tray icon")
		}
		qi := qt.NewQIcon()
		for _, s := range iconSizes {
			qi.AddPixmap(ui.Pixmap(iconImage(s)))
		}
		icon := qt.NewQSystemTrayIcon2(qi)
		icon.SetToolTip("goshot")
		icon.SetContextMenu(menu(m))
		icon.Show()
		return icon
	})
	return func() {
		ui.Invoke(func() {
			icon.Hide()
			icon.DeleteLater()
		})
	}
}

// menu builds the tray's context menu.
func menu(m Menu) *qt.QMenu {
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
	menu := qt.NewQMenu2()
	menu.SetToolTipsVisible(true)
	for _, it := range items {
		if it.separator {
			menu.AddSeparator()
			continue
		}
		act := menu.AddActionWithText(it.title)
		act.SetToolTip(it.tip)
		if it.action == nil {
			act.SetEnabled(false)
			continue
		}
		act.OnTriggered(func() { go it.action() })
	}
	return menu
}
