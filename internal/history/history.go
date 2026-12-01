// Package history keeps the most recent captures and recordings on disk
// so they can be copied, saved, edited or dragged out again after their
// Quick Access popup is gone. It has no UI: the History overlay and the
// daemon both work through Store.
package history

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
)

// MaxLimit is the most captures History can be set to remember.
const MaxLimit = 100

// thumbWidth is the width thumbnails are stored at: a tile is about 150
// logical pixels wide, so this covers 3x HiDPI.
const thumbWidth = 480

// indexName is the file that lists the entries.
const indexName = "index.json"

// ErrOff means History is set to remember nothing.
var ErrOff = errors.New("history is off")

// ErrNotFound means no entry has the given id, usually because it was
// forgotten or dropped off the end.
var ErrNotFound = errors.New("not in history")

// Kind is what an entry holds.
type Kind string

// Entry kinds.
const (
	KindImage Kind = "image"
	KindVideo Kind = "video"
)

// Entry is one remembered capture. File, Master and Thumb are absolute
// paths inside the store's folder.
type Entry struct {
	ID      string    `json:"id"`
	Kind    Kind      `json:"kind"`
	Created time.Time `json:"created"`
	// File is the image (PNG), or the recording as the user gets it (MP4
	// or GIF).
	File string `json:"file"`
	// Master is the MP4 a GIF recording was converted from, kept so Trim
	// starts from full quality; empty otherwise.
	Master string `json:"master,omitempty"`
	// Thumb is a small PNG for the overlay.
	Thumb string `json:"thumb"`
	// Saved is where the user saved it, if they did.
	Saved string `json:"saved,omitempty"`
	// Copied reports that the clipboard holds this entry.
	Copied   bool          `json:"copied,omitempty"`
	Duration time.Duration `json:"duration,omitempty"`
	// Size is File's size in bytes.
	Size int64 `json:"size"`
	// Busy marks an entry being converted; it is not stored.
	Busy bool `json:"-"`
}

// Video reports whether the entry is a recording.
func (e Entry) Video() bool { return e.Kind == KindVideo }

// Meta describes a capture being added.
type Meta struct {
	// Created is when it was taken; zero means now.
	Created time.Time
	Saved   string
	Copied  bool
}

// Store is the folder of remembered captures. It is safe for concurrent
// use.
type Store struct {
	dir string

	mu      sync.Mutex
	limit   int
	entries []Entry // newest first
	lastID  int64
	subs    map[int]func()
	nextSub int
	// loadedDropped reports that load skipped entries whose files were
	// gone, so Open writes the index again.
	loadedDropped bool
}

// Open loads the store in dir, creating the folder. Entries whose files
// are gone are dropped, files no entry uses are removed, and the newest
// limit entries are kept.
func Open(dir string, limit int) (*Store, error) {
	if err := validLimit(limit); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create history folder: %w", err)
	}
	s := &Store{dir: dir, limit: limit, subs: map[int]func(){}}
	if err := s.load(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	stored := len(s.entries)
	dropped := s.pruneLocked()
	if s.loadedDropped || len(s.entries) != stored {
		if err := s.writeLocked(); err != nil {
			return nil, err
		}
	}
	removeFiles(dropped)
	if err := s.removeOrphansLocked(); err != nil {
		return nil, err
	}
	return s, nil
}

func validLimit(n int) error {
	if n < 0 || n > MaxLimit {
		return fmt.Errorf("history limit %d is outside 0 to %d", n, MaxLimit)
	}
	return nil
}

// Limit is how many entries the store keeps.
func (s *Store) Limit() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.limit
}

// SetLimit changes how many entries are kept, dropping the oldest beyond
// it. 0 forgets everything and stops adding.
func (s *Store) SetLimit(n int) error {
	if err := validLimit(n); err != nil {
		return err
	}
	return s.mutate(func() ([]string, error) {
		s.limit = n
		return s.pruneLocked(), nil
	})
}

// List returns the entries, newest first.
func (s *Store) List() []Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.entries)
}

// Get returns the entry with id.
func (s *Store) Get(id string) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(id)
	if i < 0 {
		return Entry{}, ErrNotFound
	}
	return s.entries[i], nil
}

// Usage reports how many entries there are and how many bytes their files
// take.
func (s *Store) Usage() (count int, bytes int64) {
	entries := s.List() // stat outside the lock
	for _, e := range entries {
		for _, p := range entryFiles(e) {
			if info, err := os.Stat(p); err == nil {
				bytes += info.Size()
			}
		}
	}
	return len(entries), bytes
}

// AddImage remembers an image capture as the newest entry. It returns
// ErrOff when the limit is 0.
func (s *Store) AddImage(img image.Image, m Meta) (Entry, error) {
	if s.Limit() == 0 {
		return Entry{}, ErrOff
	}
	file, thumb, err := s.writeImage(img)
	if err != nil {
		return Entry{}, err
	}
	return s.add(Entry{Kind: KindImage, File: file, Thumb: thumb}, m)
}

// AddVideo remembers a recording as the newest entry, copying file (and
// master, the MP4 a GIF was made from, when not empty) into the store.
// thumb is its first frame and d its length. It returns ErrOff when the
// limit is 0.
func (s *Store) AddVideo(file, master string, thumb image.Image, d time.Duration, m Meta) (Entry, error) {
	if s.Limit() == 0 {
		return Entry{}, ErrOff
	}
	file, master, thumbFile, err := s.copyVideo(file, master, thumb)
	if err != nil {
		return Entry{}, err
	}
	return s.add(Entry{Kind: KindVideo, File: file, Master: master, Thumb: thumbFile, Duration: d}, m)
}

// ReplaceImage swaps an image entry's picture, after Edit….
func (s *Store) ReplaceImage(id string, img image.Image) error {
	file, thumb, err := s.writeImage(img)
	if err != nil {
		return err
	}
	return s.replace(id, []string{file, thumb}, func(e *Entry) {
		e.File, e.Thumb = file, thumb
	})
}

// ReplaceVideo swaps a recording entry's files, after Trim… or Convert to
// GIF. master is the MP4 a GIF was made from, or empty.
func (s *Store) ReplaceVideo(id, file, master string, thumb image.Image, d time.Duration) error {
	file, master, thumbFile, err := s.copyVideo(file, master, thumb)
	if err != nil {
		return err
	}
	return s.replace(id, []string{file, master, thumbFile}, func(e *Entry) {
		e.File, e.Master, e.Thumb, e.Duration = file, master, thumbFile, d
	})
}

// SetSaved records where the user saved an entry.
func (s *Store) SetSaved(id, path string) error {
	return s.update(id, func(e *Entry) { e.Saved = path })
}

// MarkCopied records that the clipboard now holds the entry with id, and
// so no other. An empty id means the clipboard holds something else.
func (s *Store) MarkCopied(id string) error {
	if s.copiedIs(id) {
		return nil // nothing changes: skip writing the index
	}
	return s.mutate(func() ([]string, error) {
		if id != "" && s.indexLocked(id) < 0 {
			return nil, ErrNotFound
		}
		for i := range s.entries {
			s.entries[i].Copied = s.entries[i].ID == id
		}
		return nil, nil
	})
}

// copiedIs reports whether id is already the only copied entry (none for
// an empty id).
func (s *Store) copiedIs(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		if e.Copied != (e.ID == id) {
			return false
		}
	}
	return id == "" || s.indexLocked(id) >= 0
}

// SetBusy marks an entry as being converted, for the overlay. It is not
// stored.
func (s *Store) SetBusy(id string, busy bool) {
	s.mu.Lock()
	if i := s.indexLocked(id); i >= 0 {
		s.entries[i].Busy = busy
	}
	s.mu.Unlock()
	s.notify()
}

// Remove forgets one entry and deletes its files. Saved copies stay.
func (s *Store) Remove(id string) error {
	return s.mutate(func() ([]string, error) {
		i := s.indexLocked(id)
		if i < 0 {
			return nil, ErrNotFound
		}
		gone := entryFiles(s.entries[i])
		s.entries = slices.Delete(s.entries, i, i+1)
		return gone, nil
	})
}

// Clear forgets every entry. Saved copies stay.
func (s *Store) Clear() error {
	return s.mutate(func() ([]string, error) {
		var gone []string
		for _, e := range s.entries {
			gone = append(gone, entryFiles(e)...)
		}
		s.entries = nil
		return gone, nil
	})
}

// Subscribe calls f after every change, from the goroutine that made it.
// The returned function stops the calls.
func (s *Store) Subscribe(f func()) (cancel func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := s.nextSub
	s.nextSub++
	s.subs[id] = f
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.subs, id)
	}
}

// add stores e (with its files already written) as the newest entry.
func (s *Store) add(e Entry, m Meta) (Entry, error) {
	e.Created, e.Saved, e.Copied, e.Size = m.Created, m.Saved, m.Copied, fileSize(e.File)
	if e.Created.IsZero() {
		e.Created = time.Now()
	}
	err := s.mutate(func() ([]string, error) {
		if s.limit == 0 { // turned off while the files were written
			return entryFiles(e), ErrOff
		}
		e.ID = s.newIDLocked()
		if e.Copied {
			for i := range s.entries {
				s.entries[i].Copied = false
			}
		}
		s.entries = slices.Insert(s.entries, 0, e)
		return s.pruneLocked(), nil
	})
	if err != nil {
		return Entry{}, err
	}
	return e, nil
}

// replace applies set to the entry with id and deletes the files it
// replaced. fresh are the new files, deleted if the entry is gone.
func (s *Store) replace(id string, fresh []string, set func(*Entry)) error {
	return s.mutate(func() ([]string, error) {
		i := s.indexLocked(id)
		if i < 0 {
			return fresh, ErrNotFound
		}
		old := entryFiles(s.entries[i])
		set(&s.entries[i])
		s.entries[i].Size = fileSize(s.entries[i].File)
		return old, nil
	})
}

// update applies set to the entry with id.
func (s *Store) update(id string, set func(*Entry)) error {
	return s.mutate(func() ([]string, error) {
		i := s.indexLocked(id)
		if i < 0 {
			return nil, ErrNotFound
		}
		set(&s.entries[i])
		return nil, nil
	})
}

// mutate runs change under the lock, writes the index when it succeeded,
// deletes the files change returned and tells the subscribers. On a
// failed change the files are deleted too: they are ones that change
// decided must not stay.
func (s *Store) mutate(change func() (gone []string, err error)) error {
	s.mu.Lock()
	gone, err := change()
	if err == nil {
		err = s.writeLocked()
	}
	s.mu.Unlock()
	removeFiles(gone)
	if err != nil {
		return err
	}
	s.notify()
	return nil
}

func (s *Store) notify() {
	s.mu.Lock()
	subs := make([]func(), 0, len(s.subs))
	for _, f := range s.subs {
		subs = append(subs, f)
	}
	s.mu.Unlock()
	for _, f := range subs {
		f()
	}
}

func (s *Store) indexLocked(id string) int {
	return slices.IndexFunc(s.entries, func(e Entry) bool { return e.ID == id })
}

// pruneLocked drops the entries beyond the limit and returns their files.
func (s *Store) pruneLocked() []string {
	if len(s.entries) <= s.limit {
		return nil
	}
	var gone []string
	for _, e := range s.entries[s.limit:] {
		gone = append(gone, entryFiles(e)...)
	}
	s.entries = s.entries[:s.limit]
	return gone
}

// newIDLocked returns an id that sorts after every earlier one, even
// within the same clock tick.
func (s *Store) newIDLocked() string {
	n := max(time.Now().UnixNano(), s.lastID+1)
	s.lastID = n
	return strconv.FormatInt(n, 36)
}

// newPath returns a fresh file name in the store with extension ext.
func (s *Store) newPath(ext string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return filepath.Join(s.dir, s.newIDLocked()+ext)
}

// writePNG encodes img into a new file in the store.
func (s *Store) writePNG(img image.Image) (string, error) {
	path := s.newPath(".png")
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", fmt.Errorf("write history image: %w", err)
	}
	if err := errors.Join(png.Encode(f, img), f.Close()); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("write history image: %w", err)
	}
	return path, nil
}

// copyIn copies src into a new file in the store with src's extension.
func (s *Store) copyIn(src string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()
	path := s.newPath(filepath.Ext(src))
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", fmt.Errorf("write history file: %w", err)
	}
	_, err = io.Copy(out, in)
	if err := errors.Join(err, out.Close()); err != nil {
		_ = os.Remove(path)
		return "", fmt.Errorf("write history file: %w", err)
	}
	return path, nil
}

// writeImage encodes img and its thumbnail into new files in the store.
func (s *Store) writeImage(img image.Image) (file, thumb string, err error) {
	if file, err = s.writePNG(img); err != nil {
		return "", "", err
	}
	if thumb, err = s.writePNG(thumbnail(img)); err != nil {
		removeFiles([]string{file})
		return "", "", err
	}
	return file, thumb, nil
}

// copyVideo copies a recording, its master (when set) and its thumbnail
// into the store. master is "" in the result when unset.
func (s *Store) copyVideo(src, srcMaster string, img image.Image) (file, master, thumb string, err error) {
	if img == nil {
		return "", "", "", errors.New("history: a recording needs a thumbnail")
	}
	defer func() {
		if err != nil {
			removeFiles([]string{file, master, thumb})
			file, master, thumb = "", "", ""
		}
	}()
	if file, err = s.copyIn(src); err != nil {
		return
	}
	if srcMaster != "" {
		if master, err = s.copyIn(srcMaster); err != nil {
			return
		}
	}
	thumb, err = s.writePNG(thumbnail(img))
	return
}

// index is the stored form of the entry list: file names relative to the
// store's folder, so the folder can move.
type index struct {
	Entries []Entry `json:"entries"`
}

func (s *Store) load() error {
	data, err := os.ReadFile(filepath.Join(s.dir, indexName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read history: %w", err)
	}
	var idx index
	if err := json.Unmarshal(data, &idx); err != nil {
		return fmt.Errorf("read history %s: %w", filepath.Join(s.dir, indexName), err)
	}
	for _, e := range idx.Entries {
		e = mapPaths(e, s.abs)
		if !allExist(entryFiles(e)) {
			s.loadedDropped = true // its files were deleted from outside recap-qt
			continue
		}
		if n, err := strconv.ParseInt(e.ID, 36, 64); err == nil {
			s.lastID = max(s.lastID, n)
		}
		s.entries = append(s.entries, e)
	}
	return nil
}

func (s *Store) abs(name string) string { return filepath.Join(s.dir, filepath.Base(name)) }

// mapPaths applies f to every file path in e.
func mapPaths(e Entry, f func(string) string) Entry {
	e.File, e.Thumb = f(e.File), f(e.Thumb)
	if e.Master != "" {
		e.Master = f(e.Master)
	}
	return e
}

// writeLocked saves the index atomically.
func (s *Store) writeLocked() error {
	idx := index{Entries: make([]Entry, len(s.entries))}
	for i, e := range s.entries {
		idx.Entries[i] = mapPaths(e, filepath.Base)
	}
	data, err := json.Marshal(idx)
	if err != nil {
		return fmt.Errorf("encode history: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, ".index-*.json")
	if err != nil {
		return fmt.Errorf("write history: %w", err)
	}
	_, werr := tmp.Write(data)
	if err := errors.Join(werr, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write history: %w", err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, indexName)); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write history: %w", err)
	}
	return nil
}

// removeOrphansLocked deletes files in the folder that no entry uses,
// such as ones left by a crash between writing a file and the index.
func (s *Store) removeOrphansLocked() error {
	used := map[string]bool{indexName: true}
	for _, e := range s.entries {
		for _, p := range entryFiles(e) {
			used[filepath.Base(p)] = true
		}
	}
	items, err := os.ReadDir(s.dir)
	if err != nil {
		return fmt.Errorf("read history folder: %w", err)
	}
	var orphans []string
	for _, it := range items {
		if !it.IsDir() && !used[it.Name()] {
			orphans = append(orphans, filepath.Join(s.dir, it.Name()))
		}
	}
	removeFiles(orphans)
	return nil
}

// entryFiles lists the files an entry owns.
func entryFiles(e Entry) []string {
	files := []string{e.File, e.Thumb}
	if e.Master != "" {
		files = append(files, e.Master)
	}
	return files
}

func allExist(paths []string) bool {
	for _, p := range paths {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return true
}

// removeFiles deletes paths. A file that cannot be deleted is left for
// the next Open to remove as an orphan.
func removeFiles(paths []string) {
	for _, p := range paths {
		if p != "" {
			_ = os.Remove(p)
		}
	}
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

// thumbnail scales img down to thumbWidth wide, keeping its aspect.
func thumbnail(img image.Image) image.Image {
	b := img.Bounds()
	if b.Dx() <= thumbWidth {
		return img
	}
	h := max(1, b.Dy()*thumbWidth/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, thumbWidth, h))
	xdraw.CatmullRom.Scale(dst, dst.Rect, img, b, xdraw.Src, nil)
	return dst
}

// LoadImage decodes an entry's PNG file (File for images, Thumb for
// either kind).
func LoadImage(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read history image: %w", err)
	}
	defer func() { _ = f.Close() }()
	img, err := png.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", path, err)
	}
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba, nil
	}
	b := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	xdraw.Draw(rgba, rgba.Rect, img, b.Min, xdraw.Src)
	return rgba, nil
}
