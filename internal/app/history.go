package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/Oppossome/recap-qt/internal/config"
	historyui "github.com/Oppossome/recap-qt/internal/gui/history"
	"github.com/Oppossome/recap-qt/internal/history"
	"github.com/Oppossome/recap-qt/internal/output"
	"github.com/Oppossome/recap-qt/internal/platform/clipboard"
	"github.com/Oppossome/recap-qt/internal/platform/record"
)

// historyRef is a capture's entry in History, so what Quick Access does
// to the capture shows there too. A nil ref (History off or unavailable)
// does nothing.
type historyRef struct {
	store *history.Store
	ready chan struct{} // closed once the entry was added, or failed to be
	id    string        // set before ready closes; empty if not added
}

// openHistory opens the History store in the user cache folder.
func openHistory(limit int) (*history.Store, error) {
	dir, err := cacheDir("history")
	if err != nil {
		return nil, err
	}
	return history.Open(dir, limit)
}

// rememberImage adds an image capture to History in the background, so
// encoding it does not hold up the Quick Access popup. Updates through the
// ref wait for it.
func rememberImage(store *history.Store, img image.Image, saved string, copied bool) *historyRef {
	if store == nil || store.Limit() == 0 {
		return nil
	}
	h := &historyRef{store: store, ready: make(chan struct{})}
	go func() {
		defer close(h.ready)
		e, err := store.AddImage(img, history.Meta{Saved: saved, Copied: copied})
		h.id = addedID(e, err)
	}()
	return h
}

// rememberVideo adds a recording to History. master is the MP4 a GIF was
// converted from, or empty. It copies the files before returning, since
// they live in a folder that goes away with the recording.
func rememberVideo(store *history.Store, file, master string, thumb image.Image, d time.Duration, saved string, copied bool) *historyRef {
	if store == nil {
		return nil
	}
	e, err := store.AddVideo(file, master, thumb, d, history.Meta{Saved: saved, Copied: copied})
	h := &historyRef{store: store, ready: make(chan struct{}), id: addedID(e, err)}
	close(h.ready)
	return h
}

// addedID is the new entry's id, or empty when it was not added. History
// is secondary to the capture itself, which already succeeded, so a
// failure is reported and the capture goes on.
func addedID(e history.Entry, err error) string {
	switch {
	case errors.Is(err, history.ErrOff):
		return ""
	case err != nil:
		slog.Warn("could not add the capture to History", "err", err)
		return ""
	}
	return e.ID
}

// setCopied records whether the clipboard holds this capture; false means
// it holds something else now, such as recognised text or the recording
// before it was trimmed or converted.
func (h *historyRef) setCopied(copied bool) {
	h.apply("mark copied", func(s *history.Store, id string) error {
		if copied {
			return s.MarkCopied(id)
		}
		return s.MarkCopied("")
	})
}

// saved records where the capture was saved.
func (h *historyRef) saved(path string) {
	h.apply("mark saved", func(s *history.Store, id string) error { return s.SetSaved(id, path) })
}

// replaceImage stores the edited image.
func (h *historyRef) replaceImage(img image.Image) {
	h.apply("update image", func(s *history.Store, id string) error { return s.ReplaceImage(id, img) })
}

// replaceVideo stores a trimmed or converted recording.
func (h *historyRef) replaceVideo(file, master string, thumb image.Image, d time.Duration) {
	h.apply("update recording", func(s *history.Store, id string) error {
		return s.ReplaceVideo(id, file, master, thumb, d)
	})
}

// apply runs change on the entry once it exists. An entry that dropped off
// or was forgotten meanwhile is not a problem; anything else is logged,
// since the capture itself is fine.
func (h *historyRef) apply(what string, change func(s *history.Store, id string) error) {
	if h == nil {
		return
	}
	<-h.ready
	if h.id == "" {
		return
	}
	err := change(h.store, h.id)
	switch {
	case err == nil, errors.Is(err, history.ErrNotFound):
	default:
		slog.Warn("could not update History", "action", what, "err", err)
	}
}

// masterOf is the MP4 to keep next to a recording's file: the master when
// the file is a GIF made from it, otherwise none.
func masterOf(file, mp4 string) string {
	if file == mp4 {
		return ""
	}
	return mp4
}

// historyActions performs the overlay's actions with the config at the
// time it opened.
func (d *Daemon) historyActions(cfg config.Config) historyui.Actions {
	store := d.history
	return historyui.Actions{
		Copy: func(ctx context.Context, e history.Entry) error {
			if err := copyEntry(ctx, e); err != nil {
				return err
			}
			return store.MarkCopied(e.ID)
		},
		Save: func(e history.Entry) (string, error) {
			path, err := saveEntry(cfg, e)
			if err != nil {
				return "", err
			}
			return path, store.SetSaved(e.ID, path)
		},
		Reveal:     revealFile,
		DragFile:   func(e history.Entry) (string, error) { return dragEntry(cfg, e) },
		ConvertGIF: func(ctx context.Context, e history.Entry) error { return convertEntry(ctx, store, e) },
	}
}

// copyEntry puts an entry on the clipboard: the picture, or a recording
// as a file (the saved one while it exists, else a copy that outlives
// the entry).
func copyEntry(ctx context.Context, e history.Entry) error {
	if e.Video() {
		// The clipboard holds a path, so it must outlive the entry.
		path, err := durableCopy(e.File, existingSaved(e))
		if err != nil {
			return err
		}
		return clipboard.WriteFile(ctx, path)
	}
	img, err := history.LoadImage(e.File)
	if err != nil {
		return err
	}
	return clipboard.WriteImage(ctx, img)
}

// saveEntry writes an entry to the screenshot folder as Quick Access's
// Save would. A stored PNG is copied as it is when the format is PNG.
func saveEntry(cfg config.Config, e history.Entry) (string, error) {
	if e.Video() {
		return fileSaver(cfg)(e.File)
	}
	if cfg.Format == output.FormatPNG {
		path, err := capturePath(cfg, time.Now())
		if err != nil {
			return "", err
		}
		return path, copyFileTo(e.File, path)
	}
	img, err := history.LoadImage(e.File)
	if err != nil {
		return "", err
	}
	return saver(cfg)(img)
}

// dragEntry writes an entry for dragging out under the name Save would
// give it. A stored PNG is copied as it is when the format is PNG.
func dragEntry(cfg config.Config, e history.Entry) (string, error) {
	if e.Video() {
		return dragCopy(e.File)
	}
	if cfg.Format == output.FormatPNG {
		dir, err := dragDir()
		if err != nil {
			return "", err
		}
		path := freePath(dir, output.Filename(time.Now(), output.FormatPNG))
		return path, copyFileTo(e.File, path)
	}
	img, err := history.LoadImage(e.File)
	if err != nil {
		return "", err
	}
	return dragImage(cfg, img)
}

// convertEntry converts a recording entry to a GIF, as Quick Access's
// Convert to GIF does: a saved MP4 stays and the GIF is saved next to it,
// and the clipboard still holds the MP4. The entry is busy meanwhile.
func convertEntry(ctx context.Context, store *history.Store, e history.Entry) error {
	store.SetBusy(e.ID, true)
	defer store.SetBusy(e.ID, false)
	tmp, err := os.MkdirTemp("", "recap-qt-gif-")
	if err != nil {
		return fmt.Errorf("create conversion folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	gif := filepath.Join(tmp, "recording.gif")
	if err := record.ToGIF(ctx, e.File, gif); err != nil {
		return fmt.Errorf("convert to GIF: %w", err)
	}
	thumb, err := history.LoadImage(e.Thumb)
	if err != nil {
		return err
	}
	if err := store.ReplaceVideo(e.ID, gif, e.File, thumb, e.Duration); err != nil {
		return err
	}
	if e.Copied {
		if err := store.MarkCopied(""); err != nil {
			return err
		}
	}
	saved := existingSaved(e)
	if saved == "" {
		return nil
	}
	gifSaved, err := saveGIFBeside(gif, saved)
	if err != nil {
		return err
	}
	return store.SetSaved(e.ID, gifSaved)
}

// editEntry opens the editor on an image entry and applies the result:
// History, the saved file and, with auto-copy, the clipboard.
func (d *Daemon) editEntry(cfg config.Config, e history.Entry) error {
	img, err := history.LoadImage(e.File)
	if err != nil {
		return err
	}
	out, ok, err := editCapture(d.ctx, CaptureAreaOptions{Config: cfg, ConfigPath: d.cfgPath}, img, nil)
	if err != nil || !ok {
		return err
	}
	if err := d.history.ReplaceImage(e.ID, out); err != nil {
		return err
	}
	if err := updateCapture(d.ctx, out, existingSaved(e), cfg.AfterCapture.Copy); err != nil {
		return err
	}
	switch {
	case cfg.AfterCapture.Copy:
		return d.history.MarkCopied(e.ID)
	case e.Copied: // the clipboard holds the image before the edit
		return d.history.MarkCopied("")
	}
	return nil
}

// trimEntry opens Trim on a recording entry and applies the result to
// History and the saved file. A GIF is trimmed from its master MP4 and
// converted again.
func (d *Daemon) trimEntry(cfg config.Config, e history.Entry) error {
	master := e.File
	if e.Master != "" {
		master = e.Master
	}
	tmp, err := os.MkdirTemp("", "recap-qt-trim-")
	if err != nil {
		return fmt.Errorf("create trim folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	first, err := thumbnail(d.ctx, master)
	if err != nil {
		return err
	}
	trimmed, ok, err := trimRecording(d.ctx, cfg, master, tmp, first.Rect.Size(), 0)
	if err != nil || !ok {
		return err
	}
	format := config.RecordMP4
	if filepath.Ext(e.File) == ".gif" {
		format = config.RecordGIF
	}
	file, err := outputFile(d.ctx, format, trimmed)
	if err != nil {
		return err
	}
	thumb, err := thumbnail(d.ctx, trimmed)
	if err != nil {
		return err
	}
	dur, err := record.Duration(d.ctx, trimmed)
	if err != nil {
		return err
	}
	if err := d.history.ReplaceVideo(e.ID, file, masterOf(file, trimmed), thumb, dur); err != nil {
		return err
	}
	if saved := existingSaved(e); saved != "" {
		if err := replaceFile(file, saved); err != nil {
			return fmt.Errorf("update saved recording: %w", err)
		}
	}
	if e.Copied { // the clipboard holds the untrimmed recording
		return d.history.MarkCopied("")
	}
	return nil
}

// existingSaved is where the entry was saved, or empty when it was not
// or the file has since been moved or deleted.
func existingSaved(e history.Entry) string {
	if e.Saved == "" {
		return ""
	}
	if _, err := os.Stat(e.Saved); err != nil {
		return ""
	}
	return e.Saved
}

// startHistory opens the History store for the daemon. Problems are
// reported and leave History unavailable; captures work without it.
func startHistory(ctx context.Context, cfg config.Config) *history.Store {
	store, err := openHistory(cfg.History.Limit)
	if err != nil {
		slog.Error("history unavailable", "err", err)
		notifyError(ctx, "recap-qt History is unavailable", err)
		return nil
	}
	return store
}

// applyHistoryLimit applies a changed limit: extra captures are dropped,
// and 0 forgets them all and hides the tray item.
func (d *Daemon) applyHistoryLimit(cfg config.Config) {
	if d.history == nil {
		return
	}
	if err := d.history.SetLimit(cfg.History.Limit); err != nil {
		slog.Warn("could not apply the History limit", "err", err)
	}
	if d.tray != nil {
		d.tray.SetHistoryVisible(cfg.History.Limit > 0)
	}
}

// ToggleHistory opens the History overlay, or puts it away when it is
// open.
func (d *Daemon) ToggleHistory() {
	if d.history == nil {
		notifyError(d.ctx, "recap-qt History is unavailable", errors.New("it could not be opened when recap-qt started; see the log"))
		return
	}
	go func() {
		if historyui.Close() {
			return
		}
		if d.busy.Load() {
			slog.Info("not opening History: a capture is in progress")
			return
		}
		if err := d.showHistory(); err != nil {
			slog.Error("history", "err", err)
			notifyError(d.ctx, "History failed", err)
		}
	}()
}

// showHistory runs the overlay, then Edit… or Trim… when the user chose
// one.
func (d *Daemon) showHistory() error {
	cfg := d.reloadConfig()
	res, err := historyui.Show(d.ctx, d.history, d.historyActions(cfg))
	switch {
	case errors.Is(err, historyui.ErrAlreadyOpen):
		return nil
	case err != nil:
		return err
	}
	switch res.Outcome {
	case historyui.Edit:
		return d.editEntry(cfg, res.Entry)
	case historyui.Trim:
		return d.trimEntry(cfg, res.Entry)
	default:
		return nil
	}
}
