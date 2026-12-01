package kit_test

import (
	"os"
	"strconv"
	"testing"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/gui/ui/uitest"
)

func TestMain(m *testing.M) { uitest.Main(m) }

func TestSegmented(t *testing.T) {
	var changes []string
	ui.Invoke(func() {
		s := kit.NewSegmented([]kit.Option{{"png", "PNG"}, {"jpeg", "JPEG"}}, "png")
		s.OnChange(func(v string) { changes = append(changes, v) })
		if got := s.Value(); got != "png" {
			t.Errorf("initial value = %q, want png", got)
		}
		s.SetValue("jpeg")
		if got := s.Value(); got != "jpeg" {
			t.Errorf("after SetValue = %q, want jpeg", got)
		}
		if len(changes) != 0 {
			t.Errorf("SetValue called OnChange: %v", changes)
		}
		s.SetValue("nope")
		if got := s.Value(); got != "" {
			t.Errorf("unknown value selected %q", got)
		}
		s.DeleteLater()
	})
}

func TestSwitchClick(t *testing.T) {
	var got []bool
	ui.Invoke(func() {
		s := kit.NewSwitch(false)
		s.OnToggled(func(on bool) { got = append(got, on) })
		s.Click()
		s.Click()
		s.DeleteLater()
	})
	if len(got) != 2 || !got[0] || got[1] {
		t.Errorf("toggles = %v, want [true false]", got)
	}
}

func TestShortcutEditRoundTrip(t *testing.T) {
	for _, v := range []string{"Print", "Shift+Print", "Ctrl+Shift+4", "Meta+S", ""} {
		got := ui.Call(func() string {
			s := kit.NewShortcutEdit(v)
			defer s.DeleteLater()
			return s.Value()
		})
		if got != v {
			t.Errorf("SetValue(%q) then Value() = %q", v, got)
		}
	}
}

func TestSliderRowShowsValue(t *testing.T) {
	text := ui.Call(func() int {
		r := kit.NewSliderRow("Padding", 0, 256, 64, func(v int) string { return "x" })
		defer r.DeleteLater()
		r.SetValue(100)
		return r.Value()
	})
	if text != 100 {
		t.Errorf("value = %d, want 100", text)
	}
}

func TestSwatchesPick(t *testing.T) {
	var picked []int
	ui.Invoke(func() {
		s := kit.NewSwatches([]kit.Swatch{{"#f00", "red"}, {"#0f0", "green"}, {"#00f", "blue"}}, 2, true)
		s.OnChange(func(i int) { picked = append(picked, i) })
		s.Select(0)
		s.Button(2).Click()
		if s.Selected() != 2 {
			t.Errorf("selected = %d, want 2", s.Selected())
		}
		s.DeleteLater()
	})
	if len(picked) != 1 || picked[0] != 2 {
		t.Errorf("OnChange calls = %v, want [2]", picked)
	}
}

func TestRowError(t *testing.T) {
	ui.Invoke(func() {
		r := kit.NewRow("Capture area", "", kit.NewShortcutEdit("Print").QWidget)
		r.SetError("Also used by Capture screen")
		if r.Error() != "Also used by Capture screen" {
			t.Errorf("error = %q", r.Error())
		}
		r.SetError("")
		r.DeleteLater()
	})
}

// TestGallery renders the kit into a PNG when RECAPQT_KIT_GALLERY names a
// file, for checking the look against doc/design-system by eye.
func TestGallery(t *testing.T) {
	out := os.Getenv("RECAPQT_KIT_GALLERY")
	if out == "" {
		t.Skip("set RECAPQT_KIT_GALLERY=out.png to render the gallery")
	}
	ok := ui.Call(func() bool {
		w := qt.NewQWidget2()
		w.SetAutoFillBackground(true)
		w.Resize(560, 720)
		l := qt.NewQVBoxLayout(w)
		l.SetContentsMargins(24, 24, 24, 24)
		l.SetSpacing(8)
		l.AddWidget(kit.PageTitle("Capture", "What happens when you finish a screenshot."))
		l.AddWidget(kit.GroupTitle("Saving").QWidget)
		g := kit.NewGroup()
		g.Add(kit.NewRow("Image format", "", kit.NewSegmented([]kit.Option{{"png", "PNG"}, {"jpeg", "JPEG"}}, "png").QWidget).QWidget)
		g.Add(kit.NewRow("Copy to the clipboard", "", kit.NewSwitch(true).QWidget).QWidget)
		r := kit.NewRow("Hide it after", "", kit.NewSpin(0, 60, 10, " s").QWidget)
		r.SetIndent(true)
		g.Add(r.QWidget)
		sr := kit.NewRow("Capture area", "Press again to stop", kit.NewShortcutEdit("Ctrl+Print").QWidget)
		sr.SetError("Also used by Record area")
		g.Add(sr.QWidget)
		g.Add(kit.NewSliderRow("Padding", 0, 256, 64, func(v int) string { return strconv.Itoa(v) + " px" }).QWidget)
		l.AddWidget(g.QWidget)
		sw := kit.NewSwatches([]kit.Swatch{
			{"qlineargradient(x1:0, y1:0, x2:1, y2:1, stop:0 #5b8def, stop:1 #a855f7)", "Iris"},
			{"#3b4252", "Slate"},
			{"#f4f5f7", "Paper"},
		}, 5, false)
		sw.Select(0)
		l.AddWidget(sw.QWidget)
		pill := kit.NewToolPill()
		pill.AddTool(icons.ImageCropSquare, "Rectangle", true).SetChecked(true)
		pill.AddTool(icons.EditorTextFields, "Text", true)
		pill.AddSeparator()
		pill.AddTool(icons.ContentUndo, "Undo", false)
		l.AddWidget(pill.QWidget)
		bar := kit.NewActionBar("Cancel", "Save")
		bar.AddStatus(kit.Hint("Done", "Enter"))
		l.AddStretch()
		l.AddWidget(bar.QWidget)
		w.Show()
		qt.QCoreApplication_ProcessEvents()
		return w.Grab().Save(out)
	})
	if !ok {
		t.Fatalf("could not save %s", out)
	}
}
