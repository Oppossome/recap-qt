package settings

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/gui/ui/uitest"
)

func TestMain(m *testing.M) { uitest.Main(m) }

func TestSaveEnablesOnlyWhenDirtyAndValid(t *testing.T) {
	ui.Invoke(func() {
		s := newSettingsUI(Options{Path: filepath.Join(t.TempDir(), "c.toml"), Config: config.Default()})
		defer s.win.Close()
		if s.bar.Primary.IsEnabled() {
			t.Error("Save is enabled before any change")
		}
		s.form.Copy = !s.form.Copy
		s.refresh()
		if !s.bar.Primary.IsEnabled() {
			t.Error("Save is disabled after a change")
		}
		s.form.HotkeyScreen = s.form.HotkeyArea // a conflict
		s.refresh()
		if s.bar.Primary.IsEnabled() {
			t.Error("Save is enabled with conflicting shortcuts")
		}
		if s.shortcutRow[1].Error() == "" {
			t.Error("the conflicting row shows no error")
		}
	})
}

// TestPages renders every page into RECAPQT_SETTINGS_SHOTS, a directory,
// for checking the layout by eye.
func TestPages(t *testing.T) {
	dir := os.Getenv("RECAPQT_SETTINGS_SHOTS")
	if dir == "" {
		t.Skip("set RECAPQT_SETTINGS_SHOTS=dir to render the pages")
	}
	ui.Invoke(func() {
		s := newSettingsUI(Options{Path: filepath.Join(t.TempDir(), "c.toml"), Config: config.Default()})
		defer s.win.Close()
		for i := range s.sidebar.Count() {
			s.sidebar.SetCurrentRow(i)
			qt.QCoreApplication_ProcessEvents()
			if !s.win.Grab().Save(filepath.Join(dir, fmt.Sprintf("settings-%d.png", i))) {
				t.Errorf("could not save page %d", i)
			}
		}
	})
}
