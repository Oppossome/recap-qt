package ui_test

import (
	"context"
	"image"
	"image/color"
	"testing"
	"time"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/gui/ui/uitest"
)

func TestMain(m *testing.M) { uitest.Main(m) }

func TestImageRoundTrip(t *testing.T) {
	src := image.NewRGBA(image.Rect(3, 5, 10, 9)) // non-zero origin, odd width
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x * 20), G: uint8(y * 20), B: 7, A: 255})
		}
	}
	got := ui.Call(func() *image.RGBA { return ui.ImageOf(ui.QImage(src)) })
	if got.Bounds().Size() != src.Bounds().Size() {
		t.Fatalf("size = %v, want %v", got.Bounds().Size(), src.Bounds().Size())
	}
	for y := range got.Bounds().Dy() {
		for x := range got.Bounds().Dx() {
			want := src.RGBAAt(src.Rect.Min.X+x, src.Rect.Min.Y+y)
			if g := got.RGBAAt(x, y); g != want {
				t.Fatalf("pixel (%d,%d) = %v, want %v", x, y, g, want)
			}
		}
	}
}

func TestPaintHelpers(t *testing.T) {
	got := ui.Call(func() *image.RGBA {
		img := qt.NewQImage3(20, 20, qt.QImage__Format_RGBA8888_Premultiplied)
		img.Fill2(qt.Transparent)
		p := qt.NewQPainter2(img.QPaintDevice)
		ui.DimOutside(p, image.Rect(0, 0, 20, 20), image.Rect(5, 5, 15, 15), color.NRGBA{A: 255})
		ui.FillCircle(p, 10, 10, 3, color.NRGBA{R: 255, A: 255})
		p.End()
		return ui.ImageOf(img)
	})
	if c := got.RGBAAt(1, 1); c.A != 255 || c.R != 0 {
		t.Errorf("outside the hole = %v, want opaque black", c)
	}
	if c := got.RGBAAt(6, 6); c.A != 0 {
		t.Errorf("inside the hole = %v, want transparent", c)
	}
	if c := got.RGBAAt(10, 10); c.R != 255 {
		t.Errorf("circle centre = %v, want red", c)
	}
}

func TestKeys(t *testing.T) {
	k := ui.NewKey(qt.Key_A, qt.ControlModifier|qt.KeypadModifier)
	if !k.Ctrl() || k.Shift() || k.Plain() {
		t.Errorf("Ctrl+A: ctrl=%v shift=%v plain=%v", k.Ctrl(), k.Shift(), k.Plain())
	}
	if k.Mods&qt.KeypadModifier != 0 {
		t.Error("NewKey kept the keypad modifier")
	}
	if !ui.NewKey(qt.Key_Enter, 0).IsEnter() || !ui.NewKey(qt.Key_Return, 0).IsEnter() {
		t.Error("Enter and Return must both count as Enter")
	}
}

func TestOnKeyOverride(t *testing.T) {
	var got []ui.Key
	ui.Invoke(func() {
		w := qt.NewQWidget2()
		ui.OnKey(w, func(k ui.Key) bool { got = append(got, k); return true })
		ev := qt.NewQKeyEvent(qt.QEvent__KeyPress, int(qt.Key_Escape), qt.ShiftModifier)
		qt.QCoreApplication_SendEvent(w.QObject, ev.QEvent)
		w.DeleteLater()
	})
	if len(got) != 1 || got[0].Code != qt.Key_Escape || !got[0].Shift() {
		t.Fatalf("keys = %+v, want one Shift+Escape", got)
	}
}

func TestEveryStopsFromInside(t *testing.T) {
	ticks := make(chan int, 10)
	n := 0
	ui.Invoke(func() {
		ui.Every(5, func() bool {
			n++
			ticks <- n
			return n < 3
		})
	})
	deadline := time.After(2 * time.Second)
	for want := 1; want <= 3; want++ {
		select {
		case got := <-ticks:
			if got != want {
				t.Fatalf("tick %d, want %d", got, want)
			}
		case <-deadline:
			t.Fatal("timer did not fire three times")
		}
	}
	select {
	case got := <-ticks:
		t.Fatalf("timer fired again (tick %d) after returning false", got)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestWindowCloseReleasesWait(t *testing.T) {
	closed := false
	w := ui.Call(func() *ui.Window {
		w := ui.NewWindow(ui.WindowOptions{Title: "test", Width: 100, Height: 80})
		w.OnClose(func() { closed = true })
		w.Show()
		return w
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // Wait closes the window itself
	w.Wait(ctx)
	if !closed {
		t.Error("close handler did not run")
	}
	ui.Invoke(w.Close) // a second Close must be harmless
}

func TestWindowPostSkipsClosedWindow(t *testing.T) {
	w := ui.Call(func() *ui.Window {
		w := ui.NewWindow(ui.WindowOptions{Title: "test", Width: 100, Height: 80})
		w.Show()
		return w
	})
	ran := make(chan string, 2)
	w.Post(func() { ran <- "open" })
	ui.Invoke(func() {}) // let the first post run
	ui.Invoke(w.Close)
	w.Post(func() { ran <- "closed" })
	ui.Invoke(func() {}) // the second post would have run by now
	close(ran)
	var got []string
	for s := range ran {
		got = append(got, s)
	}
	if len(got) != 1 || got[0] != "open" {
		t.Errorf("posts run = %v, want only the one before Close", got)
	}
}

func TestColors(t *testing.T) {
	p := ui.Call(ui.Colors)
	if p.Fg == p.Bg {
		t.Errorf("foreground and background are both %v", p.Fg)
	}
	if p.Fg.A == 0 || p.Accent.A == 0 {
		t.Errorf("palette has transparent colours: %+v", p)
	}
}
