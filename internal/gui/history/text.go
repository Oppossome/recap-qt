package history

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	hist "github.com/Oppossome/recap-qt/internal/history"
)

// columns is how many tiles a row of the grid holds.
const columns = 5

// filter picks which entries the grid shows.
type filter string

const (
	filterAll    filter = "all"
	filterImages filter = "image"
	filterVideos filter = "video"
)

func (f filter) keep(e hist.Entry) bool {
	switch f {
	case filterImages:
		return !e.Video()
	case filterVideos:
		return e.Video()
	default:
		return true
	}
}

// visible returns the entries f keeps, in order.
func visible(entries []hist.Entry, f filter) []hist.Entry {
	var out []hist.Entry
	for _, e := range entries {
		if f.keep(e) {
			out = append(out, e)
		}
	}
	return out
}

// dayLabel names the day t falls on, as seen from now: Today, Yesterday,
// a weekday and date this year, or a full date.
func dayLabel(now, t time.Time) string {
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	switch day := t.In(now.Location()); {
	case !day.Before(today):
		return "Today"
	case !day.Before(today.AddDate(0, 0, -1)):
		return "Yesterday"
	case day.Year() == now.Year():
		return day.Format("Mon 2 Jan")
	default:
		return day.Format("2 Jan 2006")
	}
}

// chipTexts lists what a tile's chips say.
func chipTexts(e hist.Entry) []string {
	return kit.CaptureChips(e.Video(), e.Duration, e.File, e.Copied, e.Saved != "")
}

// tileName is the text under a tile: the saved file's name, or the time
// the capture was taken.
func tileName(e hist.Entry) string {
	if e.Saved != "" {
		return filepath.Base(e.Saved)
	}
	return e.Created.Format("15:04")
}

// countText is the header's count against the limit, such as "14 of 20".
func countText(n, limit int) string { return fmt.Sprintf("%d of %d", n, limit) }

// moveSelection returns the index delta steps from i in a list of n
// tiles, staying inside it. -1 means nothing is selected.
func moveSelection(i, n, delta int) int {
	if n == 0 {
		return -1
	}
	if i < 0 {
		return 0
	}
	return max(0, min(n-1, i+delta))
}

// openableFile reports whether a saved file still exists, so dragging can
// use it.
func openableFile(path string) bool {
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}
