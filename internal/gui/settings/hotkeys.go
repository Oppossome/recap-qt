package settings

import (
	"strings"

	"github.com/Oppossome/recap-qt/internal/platform/hotkey"
)

// shortcutNames are the hotkey rows in display order.
var shortcutNames = []string{"Capture area", "Capture screen", "Record area", "Record screen", "Capture text", "Show history"}

// toQtShortcut converts a recap-qt hotkey ("Super+S") to Qt's portable text
// ("Meta+S") for the shortcut recorder. Hotkeys that do not parse are
// passed through so the row shows what the config holds.
func toQtShortcut(s string) string {
	h, err := hotkey.Parse(s)
	if err != nil || s == "" {
		return s
	}
	return strings.ReplaceAll(h.String(), "Super+", "Meta+")
}

// fromQtShortcut converts Qt's portable text back to recap-qt's spelling.
func fromQtShortcut(s string) string {
	return strings.ReplaceAll(s, "Meta+", "Super+")
}

// shortcutProblems returns, per row, why its hotkey cannot be used: it
// does not parse, or another row already uses it. Rows without a problem
// are absent. values are in shortcutNames order.
func shortcutProblems(values []string) map[int]string {
	problems := map[int]string{}
	canon := make([]string, len(values))
	for i, v := range values {
		h, err := hotkey.Parse(v)
		if err != nil {
			problems[i] = err.Error()
			continue
		}
		canon[i] = h.String()
	}
	for i := range values {
		if canon[i] == "" {
			continue
		}
		for j := range i {
			if canon[j] == canon[i] {
				problems[i] = "Also used by " + shortcutNames[j]
				break
			}
		}
	}
	return problems
}
