package quickaccess

import (
	"context"
	"errors"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/gui/ui/uitest"
)

func TestMain(m *testing.M) { uitest.Main(m) }

// fakeShot draws a dark window with lines of text, standing in for a capture.
func fakeShot(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{30, 31, 36, 255}
			switch {
			case y < h/14:
				c = color.RGBA{44, 46, 52, 255}
			case x < w/5:
				c = color.RGBA{37, 39, 44, 255}
			case y%(h/12) < h/40 && x > w/4 && x < w/4+((y*13)%(w/2)):
				c = color.RGBA{150, 155, 170, 255}
			}
			img.Set(x, y, c)
		}
	}
	return img
}

// TestRenderStates renders the popup in each state into
// RECAPQT_QUICKACCESS_SHOTS, a directory, for checking the layout by eye.
func TestRenderStates(t *testing.T) {
	dir := os.Getenv("RECAPQT_QUICKACCESS_SHOTS")
	if dir == "" {
		t.Skip("set RECAPQT_QUICKACCESS_SHOTS=dir to render the popup states")
	}
	conv := func(context.Context) (Converted, error) { return Converted{}, nil }
	type state struct {
		name  string
		item  Item
		a     Actions
		hover bool
		setup func(p *popup)
	}
	img := fakeShot(1280, 800)
	states := []state{
		{"resting", Item{Image: img, Copied: true}, Actions{CanOCR: true}, false, func(*popup) {}},
		{"hover", Item{Image: img, Copied: true}, Actions{CanOCR: true}, true, func(*popup) {}},
		{"saved", Item{Image: img, Copied: true, SavedPath: "/x/recap-qt_2026-11-29_14-02-11.png"}, Actions{CanOCR: true, Reveal: func(string) error { return nil }}, true, func(p *popup) {
			p.setResult(result{text: "Saved recap-qt_2026-11-29_14-02-11.png"})
		}},
		{"error", Item{Image: img}, Actions{}, false, func(p *popup) {
			p.fail("save", errors.New("open /home/me/Pictures/Screenshots: permission denied"), func() {})
			p.sync()
		}},
		{"recording", Item{Image: fakeShot(1280, 720), Video: &Video{Path: "/t/a.mp4", Duration: 12 * time.Second}}, Actions{CanTrim: true, ConvertGIF: conv}, true, func(*popup) {}},
		{"converting", Item{Image: fakeShot(1280, 720), Video: &Video{Path: "/t/a.mp4", Duration: 12 * time.Second}}, Actions{CanTrim: true, ConvertGIF: conv}, false, func(p *popup) {
			p.setResult(result{text: "Converting to GIF…"})
			p.busy = true
			p.sync()
		}},
		{"wide", Item{Image: fakeShot(3000, 200)}, Actions{CanOCR: true}, true, func(*popup) {}},
	}
	for _, s := range states {
		slot := NewSlot()
		ui.Invoke(func() {
			thumb := thumbnail(s.item.Image)
			p := newPopup(context.Background(), s.item, Options{Slot: slot, Timeout: 10 * time.Second}, s.a, thumb, backdrop(thumb))
			s.setup(p)
			qt.QCoreApplication_ProcessEvents() // lay out what setup changed
			// Offscreen, the pointer starts inside the window, so hovering is
			// set by the state rather than by the platform.
			p.hovered = s.hover
			p.sync()
			if !p.win.Grab().Save(filepath.Join(dir, s.name+".png")) {
				t.Errorf("could not save %s", s.name)
			}
			p.busy = false
			p.win.Close()
		})
		slot.Release()
	}
}
