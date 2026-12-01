package app

import (
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/output"
)

// dragCacheMaxAge is how long files written for dragging out of Quick
// Access are kept. A program that received a drop may read the file later,
// so they cannot be removed when the popup closes.
const dragCacheMaxAge = 24 * time.Hour

// cacheDir is recap-qt's folder name in the user cache folder. It is not
// created.
func cacheDir(name string) (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find cache folder: %w", err)
	}
	return filepath.Join(cache, "recap-qt", name), nil
}

// dragDir is the folder unsaved captures are written to for dragging out.
func dragDir() (string, error) {
	dir, err := cacheDir("drag")
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("create %s: %w", dir, err)
	}
	return dir, nil
}

// freePath returns dir/name, or dir/name-2.ext and so on when that file
// exists, so two drags in the same second get their own files.
func freePath(dir, name string) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	path := filepath.Join(dir, name)
	for n := 2; ; n++ {
		if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
			return path
		}
		path = filepath.Join(dir, fmt.Sprintf("%s-%d%s", stem, n, ext))
	}
}

// dragImage writes an unsaved capture for dragging out, named and encoded
// as Save would.
func dragImage(cfg config.Config, img image.Image) (string, error) {
	dir, err := dragDir()
	if err != nil {
		return "", err
	}
	path := freePath(dir, output.Filename(time.Now(), cfg.Format))
	if err := output.Save(path, img); err != nil {
		return "", err
	}
	return path, nil
}

// dragCopy copies an unsaved recording for dragging out, since the
// recording's own folder is removed when its popup is done.
func dragCopy(src string) (string, error) {
	dir, err := dragDir()
	if err != nil {
		return "", err
	}
	path := freePath(dir, recordingName(time.Now(), filepath.Ext(src)))
	if err := copyFileTo(src, path); err != nil {
		return "", err
	}
	return path, nil
}

// cleanDragCache removes drag files older than dragCacheMaxAge. Problems
// are logged: a stale file only wastes space.
func cleanDragCache() {
	dir, err := dragDir()
	if err != nil {
		slog.Warn("could not clean the drag cache", "err", err)
		return
	}
	removeOlder(dir, time.Now().Add(-dragCacheMaxAge))
}

// removeOlder removes the files in dir last modified before cutoff.
func removeOlder(dir string, cutoff time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		slog.Warn("could not clean the drag cache", "dir", dir, "err", err)
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() || !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			slog.Warn("could not remove an old drag file", "file", e.Name(), "err", err)
		}
	}
}
