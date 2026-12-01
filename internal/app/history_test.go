package app

import (
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/history"
)

func solid(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
	}
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	return img
}

func TestHistoryRefFollowsQuickAccess(t *testing.T) {
	store, err := history.Open(t.TempDir(), 5)
	if err != nil {
		t.Fatal(err)
	}
	other := rememberImage(store, solid(4, 4), "", true)
	<-other.ready // added in the background
	ref := rememberImage(store, solid(4, 4), "", false)
	if ref == nil || other == nil {
		t.Fatal("captures were not remembered")
	}
	ref.setCopied(true)
	ref.saved("/pics/a.png")
	ref.replaceImage(solid(8, 8))
	got, err := store.Get(ref.id)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Copied || got.Saved != "/pics/a.png" {
		t.Errorf("entry = %+v", got)
	}
	if o, _ := store.Get(other.id); o.Copied {
		t.Error("the older capture still reads Copied")
	}
	ref.setCopied(false)
	if got, _ := store.Get(ref.id); got.Copied {
		t.Error("Copied survived the clipboard being replaced")
	}
	// A forgotten entry and a nil ref are both fine.
	if err := store.Remove(ref.id); err != nil {
		t.Fatal(err)
	}
	ref.setCopied(true)
	var none *historyRef
	none.setCopied(true)
	none.replaceVideo("x", "", nil, time.Second)
}

func TestRememberWhileOff(t *testing.T) {
	store, err := history.Open(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if ref := rememberImage(store, solid(2, 2), "", false); ref != nil {
		t.Errorf("remembered while off: %+v", ref)
	}
	if ref := rememberImage(nil, solid(2, 2), "", false); ref != nil {
		t.Errorf("remembered without a store: %+v", ref)
	}
}

func TestSaveEntry(t *testing.T) {
	store, err := history.Open(t.TempDir(), 5)
	if err != nil {
		t.Fatal(err)
	}
	e, err := store.AddImage(solid(6, 3), history.Meta{})
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.SaveDir = t.TempDir()
	path, err := saveEntry(cfg, e)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(path) != cfg.SaveDir || filepath.Ext(path) != ".png" {
		t.Errorf("saved to %s", path)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}

func TestMasterOf(t *testing.T) {
	if got := masterOf("/t/a.mp4", "/t/a.mp4"); got != "" {
		t.Errorf("an MP4 has no master: %q", got)
	}
	if got := masterOf("/t/a.gif", "/t/a.mp4"); got != "/t/a.mp4" {
		t.Errorf("a GIF's master = %q", got)
	}
}
