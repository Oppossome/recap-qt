// Package uitest runs a package's tests with a headless QApplication, so
// widgets and painting work without a display.
package uitest

import (
	"os"
	"testing"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// Main runs m under an offscreen QApplication and exits with its result.
// Call it from TestMain. Tests touch Qt objects through ui.Invoke or
// ui.Call, which run on the main thread.
func Main(m *testing.M) {
	if err := os.Setenv("QT_QPA_PLATFORM", "offscreen"); err != nil {
		panic(err)
	}
	code := 0
	ui.Run(func() error {
		code = m.Run()
		return nil
	}, func(error) int { return code })
}
