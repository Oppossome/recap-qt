package settings

import (
	"fmt"
	"log/slog"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/history"
)

// historySection adds the History group to the General page: how many
// captures to keep and, when the store is reachable, what it holds now
// with Clear….
func (s *settingsUI) historySection(l *qt.QVBoxLayout) {
	f := &s.form
	rows := []*qt.QWidget{
		kit.NewRow("Remember recent captures", "The oldest is forgotten when a new one doesn't fit. 0 turns History off.",
			s.numberSpin(&f.HistoryLimit, 0, history.MaxLimit, "").QWidget).QWidget,
	}
	if s.opts.HistoryUsage != nil && s.opts.ClearHistory != nil {
		clear := kit.Button("Clear…")
		s.historyRow = kit.NewRow("Stored captures", "", clear.QWidget)
		s.showHistoryUsage()
		clear.OnClicked(s.confirmClearHistory)
		rows = append(rows, s.historyRow.QWidget)
	}
	section(l, "History", rows...)
}

// showHistoryUsage puts what History holds into the row's subtitle.
func (s *settingsUI) showHistoryUsage() {
	count, bytes := s.opts.HistoryUsage()
	s.historyRow.SetSubtitle(usageText(count, bytes))
}

// usageText describes what History holds, such as "14 captures · 38 MB".
func usageText(count int, bytes int64) string {
	switch count {
	case 0:
		return "Nothing stored"
	case 1:
		return "1 capture · " + ui.FormatBytes(bytes)
	default:
		return fmt.Sprintf("%d captures · %s", count, ui.FormatBytes(bytes))
	}
}

// confirmClearHistory asks before forgetting every stored capture.
func (s *settingsUI) confirmClearHistory() {
	count, _ := s.opts.HistoryUsage()
	if count == 0 {
		return
	}
	answer := qt.QMessageBox_Question5(s.win.QWidget, "Clear History",
		fmt.Sprintf("Forget all %d captures? Saved files stay in the folder.", count),
		qt.QMessageBox__Yes|qt.QMessageBox__Cancel)
	if answer != qt.QMessageBox__Yes {
		return
	}
	if err := s.opts.ClearHistory(); err != nil {
		slog.Error("clear history", "err", err)
		s.status.SetText(fmt.Sprintf("Could not clear History: %v", err))
		return
	}
	s.showHistoryUsage()
}
