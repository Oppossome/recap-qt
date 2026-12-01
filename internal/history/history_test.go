package history

import (
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func testImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = c.R, c.G, c.B, c.A
	}
	return img
}

func open(t *testing.T, dir string, limit int) *Store {
	t.Helper()
	s, err := Open(dir, limit)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func addImage(t *testing.T, s *Store, m Meta) Entry {
	t.Helper()
	e, err := s.AddImage(testImage(8, 5, color.RGBA{R: 200, A: 255}), m)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func ids(entries []Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.ID
	}
	return out
}

// files lists the files in dir other than the index.
func files(t *testing.T, dir string) []string {
	t.Helper()
	items, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, it := range items {
		if it.Name() != indexName {
			out = append(out, it.Name())
		}
	}
	return out
}

func TestAddListsNewestFirstAndPrunes(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, 2)
	a := addImage(t, s, Meta{})
	b := addImage(t, s, Meta{})
	c := addImage(t, s, Meta{})
	if got := ids(s.List()); !slices.Equal(got, []string{c.ID, b.ID}) {
		t.Fatalf("entries = %v, want [%s %s]", got, c.ID, b.ID)
	}
	if _, err := s.Get(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(oldest) = %v, want ErrNotFound", err)
	}
	if n := len(files(t, dir)); n != 4 { // two images and two thumbnails
		t.Errorf("%d files left, want 4", n)
	}
	if c.Size == 0 || c.Kind != KindImage || c.Created.IsZero() {
		t.Errorf("entry = %+v", c)
	}
}

func TestSetLimitDropsOldestAndZeroTurnsOff(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, 5)
	addImage(t, s, Meta{})
	newest := addImage(t, s, Meta{})
	if err := s.SetLimit(1); err != nil {
		t.Fatal(err)
	}
	if got := ids(s.List()); !slices.Equal(got, []string{newest.ID}) {
		t.Fatalf("entries = %v", got)
	}
	if err := s.SetLimit(0); err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 0 || len(files(t, dir)) != 0 {
		t.Fatalf("limit 0 kept %v / %v", s.List(), files(t, dir))
	}
	if _, err := s.AddImage(testImage(2, 2, color.RGBA{A: 255}), Meta{}); !errors.Is(err, ErrOff) {
		t.Errorf("AddImage with limit 0 = %v, want ErrOff", err)
	}
	if err := s.SetLimit(MaxLimit + 1); err == nil {
		t.Error("SetLimit above the maximum succeeded")
	}
}

func TestReopenRestoresAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, 5)
	kept := addImage(t, s, Meta{Saved: "/pics/a.png", Copied: true})
	gone := addImage(t, s, Meta{})
	if err := os.Remove(gone.File); err != nil { // deleted from outside recap-qt
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "stray.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	s = open(t, dir, 5)
	list := s.List()
	if got := ids(list); !slices.Equal(got, []string{kept.ID}) {
		t.Fatalf("entries after reopening = %v, want [%s]", got, kept.ID)
	}
	if e := list[0]; e.Saved != "/pics/a.png" || !e.Copied || e.File != kept.File || e.Thumb != kept.Thumb {
		t.Errorf("entry after reopening = %+v, want %+v", e, kept)
	}
	if got := files(t, dir); !slices.Equal(got, []string{filepath.Base(kept.File), filepath.Base(kept.Thumb)}) &&
		!slices.Equal(got, []string{filepath.Base(kept.Thumb), filepath.Base(kept.File)}) {
		t.Errorf("files after reopening = %v", got)
	}
	// New ids still sort after the restored ones.
	if e := addImage(t, s, Meta{}); e.ID <= kept.ID {
		t.Errorf("new id %s does not sort after %s", e.ID, kept.ID)
	}
}

func TestOpenRejectsCorruptIndex(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, indexName), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(dir, 5); err == nil {
		t.Fatal("Open accepted a corrupt index")
	}
}

func TestMarkCopiedIsExclusive(t *testing.T) {
	s := open(t, t.TempDir(), 5)
	a := addImage(t, s, Meta{Copied: true})
	b := addImage(t, s, Meta{Copied: true}) // copying b replaced a on the clipboard
	copied := func() []bool {
		var out []bool
		for _, e := range s.List() {
			out = append(out, e.Copied)
		}
		return out
	}
	if got := copied(); !slices.Equal(got, []bool{true, false}) {
		t.Fatalf("copied after adding = %v", got)
	}
	if err := s.MarkCopied(a.ID); err != nil {
		t.Fatal(err)
	}
	if got := copied(); !slices.Equal(got, []bool{false, true}) {
		t.Fatalf("copied after MarkCopied(a) = %v", got)
	}
	if err := s.MarkCopied(""); err != nil {
		t.Fatal(err)
	}
	if got := copied(); !slices.Equal(got, []bool{false, false}) {
		t.Fatalf("copied after MarkCopied(\"\") = %v", got)
	}
	if err := s.MarkCopied("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("MarkCopied(unknown) = %v", err)
	}
	_ = b
}

func TestReplaceImageSwapsFiles(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, 5)
	e := addImage(t, s, Meta{})
	if err := s.ReplaceImage(e.ID, testImage(600, 300, color.RGBA{B: 200, A: 255})); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.File == e.File || got.Thumb == e.Thumb {
		t.Fatalf("files not replaced: %+v", got)
	}
	if _, err := os.Stat(e.File); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("old file still there: %v", err)
	}
	if n := len(files(t, dir)); n != 2 {
		t.Errorf("%d files, want 2", n)
	}
	if err := s.ReplaceImage("nope", testImage(2, 2, color.RGBA{A: 255})); !errors.Is(err, ErrNotFound) {
		t.Errorf("ReplaceImage(unknown) = %v", err)
	}
	if n := len(files(t, dir)); n != 2 {
		t.Errorf("a failed replace left files behind: %d", n)
	}
}

func TestVideoEntries(t *testing.T) {
	dir := t.TempDir()
	src := t.TempDir()
	mp4 := filepath.Join(src, "rec.mp4")
	gif := filepath.Join(src, "rec.gif")
	for _, p := range []string{mp4, gif} {
		if err := os.WriteFile(p, []byte("data "+p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := open(t, dir, 5)
	thumb := testImage(1280, 720, color.RGBA{G: 200, A: 255})
	e, err := s.AddVideo(mp4, "", thumb, 12*time.Second, Meta{})
	if err != nil {
		t.Fatal(err)
	}
	if !e.Video() || e.Master != "" || filepath.Ext(e.File) != ".mp4" || e.Duration != 12*time.Second {
		t.Fatalf("entry = %+v", e)
	}
	if err := s.ReplaceVideo(e.ID, gif, mp4, thumb, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Ext(got.File) != ".gif" || filepath.Ext(got.Master) != ".mp4" || got.Duration != 10*time.Second {
		t.Fatalf("after convert = %+v", got)
	}
	if n := len(files(t, dir)); n != 3 {
		t.Errorf("%d files, want gif, master and thumbnail", n)
	}
	if _, err := s.AddVideo(mp4, "", nil, 0, Meta{}); err == nil {
		t.Error("AddVideo without a thumbnail succeeded")
	}
	count, bytes := s.Usage()
	if count != 1 || bytes == 0 {
		t.Errorf("Usage = %d, %d", count, bytes)
	}
}

func TestRemoveClearAndSubscribe(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, 5)
	changes := 0
	cancel := s.Subscribe(func() { changes++ })
	a := addImage(t, s, Meta{})
	addImage(t, s, Meta{})
	if err := s.Remove(a.ID); err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 1 || len(files(t, dir)) != 2 {
		t.Fatalf("after Remove: %d entries, %v", len(s.List()), files(t, dir))
	}
	if err := s.Remove(a.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second Remove = %v", err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if len(s.List()) != 0 || len(files(t, dir)) != 0 {
		t.Fatal("Clear left entries or files")
	}
	if changes != 4 {
		t.Errorf("%d change notifications, want 4", changes)
	}
	cancel()
	addImage(t, s, Meta{})
	if changes != 4 {
		t.Error("notified after cancel")
	}
}

func TestBusyIsNotStored(t *testing.T) {
	dir := t.TempDir()
	s := open(t, dir, 5)
	e := addImage(t, s, Meta{})
	s.SetBusy(e.ID, true)
	if got, _ := s.Get(e.ID); !got.Busy {
		t.Fatal("SetBusy did not mark the entry")
	}
	if err := s.SetSaved(e.ID, "/pics/x.png"); err != nil {
		t.Fatal(err)
	}
	s = open(t, dir, 5)
	if got, _ := s.Get(e.ID); got.Busy || got.Saved != "/pics/x.png" {
		t.Errorf("reopened entry = %+v", got)
	}
}

func TestThumbnailWidth(t *testing.T) {
	if b := thumbnail(testImage(1920, 1080, color.RGBA{A: 255})).Bounds(); b.Dx() != thumbWidth || b.Dy() != 270 {
		t.Errorf("thumbnail = %v", b)
	}
	small := testImage(100, 50, color.RGBA{A: 255})
	if thumbnail(small) != image.Image(small) {
		t.Error("a small image was scaled")
	}
}
