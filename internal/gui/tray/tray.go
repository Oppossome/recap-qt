// Package tray shows recap-qt's system tray icon and menu (QSystemTrayIcon:
// a StatusNotifierItem on Linux desktops, the notification area on
// Windows).
package tray

import (
	"log/slog"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/appinfo"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// Menu holds the actions behind the tray menu items. They run on their own
// goroutines, so they may block. Text capture and recording are also
// reachable from Capture Area through the capture screen's mode bar.
type Menu struct {
	CaptureArea   func()
	CaptureScreen func()
	// Record starts an area recording, or stops the running one.
	Record func()
	// History opens the History overlay of recent captures.
	History    func()
	OpenFolder func()
	Settings   func()
	Quit       func()
}

// Labels of the record item, idle and while recording.
const (
	recordLabel = "Record Area"
	stopLabel   = "Stop Recording"
)

// iconSizes are the pixmaps the tray picks from.
var iconSizes = []int{16, 22, 24, 32, 48, 64}

// Tray is the tray icon and its menu.
type Tray struct {
	icon    *qt.QSystemTrayIcon
	record  *qt.QAction
	history *qt.QAction
}

// Start shows the tray icon. It must not be called on the main thread.
func Start(m Menu) *Tray {
	return ui.Call(func() *Tray {
		if !qt.QSystemTrayIcon_IsSystemTrayAvailable() {
			slog.Warn("no system tray; recap-qt runs without a tray icon")
		}
		qi := qt.NewQIcon()
		for _, s := range iconSizes {
			qi.AddPixmap(ui.Pixmap(appinfo.Icon(s)))
		}
		t := &Tray{icon: qt.NewQSystemTrayIcon2(qi)}
		t.icon.SetToolTip(appinfo.Name)
		t.icon.SetContextMenu(t.menu(m))
		t.icon.Show()
		return t
	})
}

// SetRecording switches the record item between starting and stopping. It
// does not wait for the main thread, so callers may hold locks.
func (t *Tray) SetRecording(recording bool) {
	ui.Post(func() { t.record.SetText(recordingLabel(recording)) })
}

// SetHistoryVisible shows or hides the History item, which is hidden
// while History is off. It does not wait for the main thread.
func (t *Tray) SetHistoryVisible(visible bool) {
	ui.Post(func() { t.history.SetVisible(visible) })
}

// Stop removes the tray icon.
func (t *Tray) Stop() {
	ui.Invoke(func() {
		t.icon.Hide()
		t.icon.DeleteLater()
	})
}

func recordingLabel(recording bool) string {
	if recording {
		return stopLabel
	}
	return recordLabel
}

// menu builds the tray's context menu.
func (t *Tray) menu(m Menu) *qt.QMenu {
	menu := qt.NewQMenu2()
	add := func(title string, action func()) *qt.QAction {
		act := menu.AddActionWithText(title)
		if action == nil {
			act.SetEnabled(false)
			return act
		}
		act.OnTriggered(func() { go action() })
		return act
	}
	add("Capture Area", m.CaptureArea)
	add("Capture Screen", m.CaptureScreen)
	t.record = add(recordLabel, m.Record)
	t.history = add("History…", m.History)
	menu.AddSeparator()
	add("Open Screenshots Folder", m.OpenFolder)
	add("Settings…", m.Settings)
	menu.AddSeparator()
	add("Quit recap-qt", m.Quit)
	return menu
}
