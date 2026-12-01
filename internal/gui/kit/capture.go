package kit

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// CaptureChips lists what a capture's chips say, as Quick Access and
// History show them: a recording's length and its file's format, then
// what already happened to the capture.
func CaptureChips(video bool, length time.Duration, file string, copied, saved bool) []string {
	var chips []string
	if video {
		chip := "▶ " + ui.FormatDuration(length.Round(time.Second))
		if ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(file), ".")); ext != "" {
			chip += " · " + ext
		}
		chips = append(chips, chip)
	}
	if copied {
		chips = append(chips, "✓ Copied")
	}
	if saved {
		chips = append(chips, "✓ Saved")
	}
	return chips
}

// MainAction is the capture action that gets the accent.
type MainAction int

// Main actions.
const (
	MainNone MainAction = iota
	MainCopy
	MainSave
)

// PrimaryAction picks the accent for Copy and Save: whichever has not
// happened yet, Copy first.
func PrimaryAction(copied, saved bool) MainAction {
	switch {
	case !copied:
		return MainCopy
	case !saved:
		return MainSave
	default:
		return MainNone
	}
}
