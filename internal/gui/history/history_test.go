package history

import (
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/gui/ui/uitest"
	hist "github.com/Oppossome/recap-qt/internal/history"
)

func TestMain(m *testing.M) { uitest.Main(m) }

func TestOverlayKey(t *testing.T) {
	ctrl, shift := qt.ControlModifier, qt.ShiftModifier
	for _, tc := range []struct {
		code qt.Key
		mods qt.KeyboardModifier
		want keyAction
	}{
		{qt.Key_Escape, 0, keyClose},
		{qt.Key_Left, 0, keyLeft},
		{qt.Key_Down, 0, keyDown},
		{qt.Key_Return, 0, keyCopyClose},
		{qt.Key_Enter, 0, keyCopyClose},
		{qt.Key_Delete, 0, keyForget},
		{qt.Key_Menu, 0, keyMenu},
		{qt.Key_F10, shift, keyMenu},
		{qt.Key_F10, 0, keyNone},
		{qt.Key_C, ctrl, keyCopy},
		{qt.Key_S, ctrl, keySave},
		{qt.Key_E, ctrl, keyEdit},
		{qt.Key_T, ctrl, keyTrim},
		{qt.Key_G, ctrl, keyGIF},
		{qt.Key_C, ctrl | shift, keyNone},
		{qt.Key_C, 0, keyNone},
	} {
		if got := overlayKey(ui.NewKey(tc.code, tc.mods)); got != tc.want {
			t.Errorf("overlayKey(%#x, %#x) = %v, want %v", int(tc.code), int(tc.mods), got, tc.want)
		}
	}
}

func TestDayLabel(t *testing.T) {
	now := time.Date(2026, 11, 29, 14, 2, 0, 0, time.Local)
	for at, want := range map[time.Time]string{
		time.Date(2026, 11, 29, 0, 0, 1, 0, time.Local):   "Today",
		time.Date(2026, 11, 28, 23, 59, 0, 0, time.Local): "Yesterday",
		time.Date(2026, 11, 26, 9, 0, 0, 0, time.Local):   "Thu 26 Nov",
		time.Date(2025, 12, 31, 9, 0, 0, 0, time.Local):   "31 Dec 2025",
	} {
		if got := dayLabel(now, at); got != want {
			t.Errorf("dayLabel(%v) = %q, want %q", at, got, want)
		}
	}
}

func TestChipsAndName(t *testing.T) {
	created := time.Date(2026, 11, 29, 9, 30, 0, 0, time.Local)
	shot := hist.Entry{Kind: hist.KindImage, File: "/h/a.png", Created: created, Copied: true}
	if got := chipTexts(shot); !slices.Equal(got, []string{"✓ Copied"}) {
		t.Errorf("image chips = %v", got)
	}
	if got := tileName(shot); got != "09:30" {
		t.Errorf("unsaved name = %q", got)
	}
	rec := hist.Entry{Kind: hist.KindVideo, File: "/h/b.gif", Duration: 24 * time.Second, Saved: "/pics/recap-qt_1.gif"}
	if got := chipTexts(rec); !slices.Equal(got, []string{"▶ 0:24 · GIF", "✓ Saved"}) {
		t.Errorf("recording chips = %v", got)
	}
	if got := tileName(rec); got != "recap-qt_1.gif" {
		t.Errorf("saved name = %q", got)
	}
}

func TestFilterAndSelection(t *testing.T) {
	entries := []hist.Entry{{ID: "a", Kind: hist.KindImage}, {ID: "b", Kind: hist.KindVideo}, {ID: "c", Kind: hist.KindImage}}
	ids := func(es []hist.Entry) (out []string) {
		for _, e := range es {
			out = append(out, e.ID)
		}
		return out
	}
	if got := ids(visible(entries, filterImages)); !slices.Equal(got, []string{"a", "c"}) {
		t.Errorf("images = %v", got)
	}
	if got := ids(visible(entries, filterVideos)); !slices.Equal(got, []string{"b"}) {
		t.Errorf("videos = %v", got)
	}
	for _, tc := range []struct{ i, n, delta, want int }{
		{-1, 3, 1, 0}, {0, 3, -1, 0}, {1, 3, 1, 2}, {2, 3, 5, 2}, {0, 0, 1, -1}, {7, 12, -5, 2},
	} {
		if got := moveSelection(tc.i, tc.n, tc.delta); got != tc.want {
			t.Errorf("moveSelection(%d, %d, %d) = %d, want %d", tc.i, tc.n, tc.delta, got, tc.want)
		}
	}
}

func TestCoverRect(t *testing.T) {
	for _, tc := range []struct {
		src, dst image.Point
		want     image.Rectangle
	}{
		{image.Pt(1600, 1000), image.Pt(160, 100), image.Rect(0, 0, 1600, 1000)},
		{image.Pt(2000, 1000), image.Pt(160, 100), image.Rect(200, 0, 1800, 1000)},
		{image.Pt(1000, 1000), image.Pt(160, 100), image.Rect(0, 187, 1000, 812)},
	} {
		if got := coverRect(tc.src, tc.dst); got != tc.want {
			t.Errorf("coverRect(%v, %v) = %v, want %v", tc.src, tc.dst, got, tc.want)
		}
	}
}

// fakeStore fills a store with a few screenshots and recordings.
func fakeStore(t *testing.T) *hist.Store {
	t.Helper()
	s, err := hist.Open(t.TempDir(), 20)
	if err != nil {
		t.Fatal(err)
	}
	shot := func(c color.RGBA) *image.RGBA {
		img := image.NewRGBA(image.Rect(0, 0, 1280, 800))
		for y := range 800 {
			for x := range 1280 {
				switch {
				case y < 60:
					img.Set(x, y, color.RGBA{44, 46, 52, 255})
				case x < 250:
					img.Set(x, y, color.RGBA{37, 39, 44, 255})
				case y%70 < 12 && x > 300 && x < 300+(y*7)%700:
					img.Set(x, y, c)
				default:
					img.Set(x, y, color.RGBA{30, 31, 36, 255})
				}
			}
		}
		return img
	}
	video := filepath.Join(t.TempDir(), "rec.mp4")
	if err := os.WriteFile(video, []byte("not really a video"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	add := func(img image.Image, m hist.Meta) {
		if _, err := s.AddImage(img, m); err != nil {
			t.Fatal(err)
		}
	}
	add(shot(color.RGBA{230, 165, 10, 255}), hist.Meta{Created: now.Add(-26 * time.Hour), Saved: "/p/recap-qt_2026-11-28_15-21-04.png"})
	if _, err := s.AddVideo(video, "", shot(color.RGBA{46, 194, 126, 255}), 8*time.Second, hist.Meta{Created: now.Add(-25 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	add(shot(color.RGBA{192, 97, 203, 255}), hist.Meta{Created: now.Add(-3 * time.Hour), Copied: true})
	if _, err := s.AddVideo(video, "", shot(color.RGBA{51, 199, 222, 255}), 24*time.Second, hist.Meta{Created: now.Add(-2 * time.Hour), Saved: "/p/recap-qt_2026-11-29_10-15-00.mp4"}); err != nil {
		t.Fatal(err)
	}
	add(shot(color.RGBA{61, 139, 255, 255}), hist.Meta{Created: now.Add(-time.Minute), Copied: true})
	return s
}

func TestOverlaySelectsNewestAndForgets(t *testing.T) {
	store := fakeStore(t)
	ui.Invoke(func() {
		o := newOverlay(context.Background(), store, Actions{})
		defer o.win.Close()
		newest := store.List()[0]
		if o.selected != newest.ID || len(o.tiles) != 5 {
			t.Fatalf("selected %q of %d tiles, want %q of 5", o.selected, len(o.tiles), newest.ID)
		}
		o.handleKey(ui.NewKey(qt.Key_Right, 0))
		second := store.List()[1].ID
		if o.selected != second {
			t.Fatalf("after Right, selected %q, want %q", o.selected, second)
		}
		o.handleKey(ui.NewKey(qt.Key_Delete, 0))
		qt.QCoreApplication_ProcessEvents()
		o.reload() // the store notifies through Post
		if len(store.List()) != 4 || len(o.tiles) != 4 {
			t.Fatalf("after Delete: %d entries, %d tiles", len(store.List()), len(o.tiles))
		}
		if o.selected == second || o.selected == "" {
			t.Errorf("selection after Delete = %q", o.selected)
		}
		o.handleKey(ui.NewKey(qt.Key_Menu, 0))
		if !o.menu.IsOpen() {
			t.Error("the Menu key did not open the menu")
		}
		o.handleKey(ui.NewKey(qt.Key_Escape, 0))
		if o.menu.IsOpen() || o.closing {
			t.Errorf("Escape should close only the menu: menu open %v, closing %v", o.menu.IsOpen(), o.closing)
		}
		o.handleKey(ui.NewKey(qt.Key_Escape, 0))
		if !o.closing {
			t.Error("a second Escape did not close the overlay")
		}
	})
}

// TestRender renders the overlay into RECAPQT_HISTORY_SHOTS, a directory,
// for checking the layout by eye.
func TestRender(t *testing.T) {
	dir := os.Getenv("RECAPQT_HISTORY_SHOTS")
	if dir == "" {
		t.Skip("set RECAPQT_HISTORY_SHOTS=dir to render the overlay")
	}
	store := fakeStore(t)
	conv := func(context.Context, hist.Entry) error { return nil }
	ui.Invoke(func() {
		o := newOverlay(context.Background(), store, Actions{ConvertGIF: conv})
		defer o.win.Close()
		o.win.Resize(1280, 800)
		qt.QCoreApplication_ProcessEvents()
		settle := func(s sheetState) {
			o.state = s
			o.y, o.scrim = o.targetY(s), targetScrim(s)
			o.layout()
			qt.QCoreApplication_ProcessEvents()
		}
		save := func(name string) {
			if !o.win.Grab().Save(filepath.Join(dir, name+".png")) {
				t.Errorf("could not save %s", name)
			}
		}
		settle(stateOpen)
		save("open")
		o.handleKey(ui.NewKey(qt.Key_Right, 0))
		o.handleKey(ui.NewKey(qt.Key_Menu, 0))
		save("menu")
		o.menu.Close()
		store.SetBusy(store.List()[1].ID, true)
		o.reload()
		o.result.set("Converting 10:15 to GIF…", false, true)
		save("converting")
		settle(statePeek)
		save("dragging")
		o.askClear()
		settle(stateOpen)
		save("confirm")
	})
}
