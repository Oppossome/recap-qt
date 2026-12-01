package settings

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/output"
	"github.com/Oppossome/recap-qt/internal/platform/autostart"
)

// WindowTitle identifies the settings window.
const WindowTitle = "recap-qt settings"

// Options configures the settings window.
type Options struct {
	// Path is the config file to write.
	Path   string
	Config config.Config
	// StartAtLogin is the current autostart state.
	StartAtLogin bool
	// OnSaved is called after a successful save with the new config.
	OnSaved func(config.Config)
	// EditBeautify, when set, opens the editor to change the default
	// Beautify style, starting from current. It is called on the main
	// thread and must not block; it calls saved on the main thread with
	// the table it stored. Without it the Beautify page only shows the
	// style.
	EditBeautify func(current config.Beautify, saved func(config.Beautify))
	// HistoryUsage reports how many captures History holds and their size
	// in bytes, and ClearHistory forgets them. Without them the General
	// page shows only the limit.
	HistoryUsage func() (count int, bytes int64)
	ClearHistory func() error
}

// Show opens the settings window and blocks until it is closed.
func Show(ctx context.Context, opts Options) error {
	w := ui.Call(func() *ui.Window { return newSettingsUI(opts).win })
	w.Wait(ctx)
	return nil
}

// settingsUI binds kit widgets to a Form; every widget writes its field on
// change, so form is always current.
type settingsUI struct {
	win     *ui.Window
	opts    Options
	form    Form
	initial Form

	shortcuts   []*kit.ShortcutEdit
	shortcutRow []*kit.Row
	bar         *kit.ActionBar
	sidebar     *kit.Sidebar
	status      *qt.QLabel
	popupRow    *kit.Row
	historyRow  *kit.Row
}

func newSettingsUI(opts Options) *settingsUI {
	s := &settingsUI{opts: opts, form: FormFromConfig(opts.Config, opts.StartAtLogin)}
	s.initial = s.form
	s.win = ui.NewWindow(ui.WindowOptions{Title: WindowTitle, Width: 820, Height: 690, MinWidth: 640, MinHeight: 480})

	pages := []struct {
		item  kit.SidebarItem
		build func() *qt.QWidget
	}{
		{kit.SidebarItem{Icon: icons.ImageCropFree, Label: "Capture"}, s.capturePage},
		{kit.SidebarItem{Icon: icons.HardwareKeyboard, Label: "Shortcuts"}, s.shortcutsPage},
		{kit.SidebarItem{Icon: icons.AVFiberManualRecord, Label: "Recording"}, s.recordingPage},
		{kit.SidebarItem{Icon: icons.EditorShortText, Label: "Text recognition"}, s.ocrPage},
		{kit.SidebarItem{Icon: icons.ImagePalette, Label: "Beautify"}, s.beautifyPage},
		{kit.SidebarItem{Icon: icons.ActionSettings, Label: "General"}, s.generalPage},
	}
	items := make([]kit.SidebarItem, len(pages))
	stack := qt.NewQStackedWidget2()
	for i, p := range pages {
		items[i] = p.item
		stack.AddWidget(kit.ScrollPage(p.build()).QWidget)
	}
	sidebar := kit.NewSidebar(items)
	sidebar.OnCurrentRowChanged(stack.SetCurrentIndex)
	s.sidebar = sidebar

	body := qt.NewQWidget2()
	bl := qt.NewQHBoxLayout(body)
	bl.SetContentsMargins(0, 0, 0, 0)
	bl.SetSpacing(0)
	bl.AddWidget(sidebar.QWidget)
	bl.AddWidget2(stack.QWidget, 1)

	s.bar = kit.NewActionBar("Cancel", "Save")
	s.status = qt.NewQLabel2()
	s.status.SetWordWrap(true)
	s.bar.AddStatus(s.status.QWidget)
	s.bar.Cancel.OnClicked(func() { s.win.Close() })
	s.bar.Primary.OnClicked(s.apply)

	root := qt.NewQVBoxLayout(s.win.QWidget)
	root.SetContentsMargins(0, 0, 0, 0)
	root.SetSpacing(0)
	root.AddWidget2(body, 1)
	root.AddWidget(s.bar.QWidget)

	ui.OnKey(s.win.QWidget, func(k ui.Key) bool {
		if k.Code == qt.Key_Escape && k.Plain() {
			s.win.Close()
			return true
		}
		return false
	})
	s.refresh()
	s.win.Show()
	return s
}

// page returns an empty page with its title; callers add groups to it.
func page(title, subtitle string) (*qt.QWidget, *qt.QVBoxLayout) {
	w := qt.NewQWidget2()
	l := qt.NewQVBoxLayout(w)
	l.SetContentsMargins(kit.S6, kit.S5, kit.S6, kit.S6)
	l.SetSpacing(kit.S2)
	l.AddWidget(kit.PageTitle(title, subtitle))
	l.AddSpacing(kit.S3)
	return w, l
}

// section adds a group title (when not empty) and a group to l.
func section(l *qt.QVBoxLayout, title string, rows ...*qt.QWidget) {
	if title != "" {
		l.AddSpacing(kit.S2)
		l.AddWidget(kit.GroupTitle(title).QWidget)
	}
	g := kit.NewGroup()
	for _, r := range rows {
		g.Add(r)
	}
	l.AddWidget(g.QWidget)
}

func (s *settingsUI) capturePage() *qt.QWidget {
	f := &s.form
	w, l := page("Capture", "What happens when you finish a screenshot.")

	folder := qt.NewQWidget2()
	fl := qt.NewQHBoxLayout(folder)
	fl.SetContentsMargins(0, 0, 0, 0)
	fl.SetSpacing(kit.S2)
	dir := qt.NewQLineEdit3(f.SaveDir)
	dir.SetPlaceholderText("~/Pictures/Screenshots")
	dir.SetFixedWidth(230)
	dir.OnTextChanged(func(v string) { f.SaveDir = v; s.refresh() })
	browse := qt.NewQToolButton2()
	browse.SetIcon(ui.Icon(icons.FileFolderOpen, 16, ui.Colors().Fg))
	browse.SetToolTip("Choose folder…")
	browse.SetFixedSize2(32, 32)
	browse.OnClicked(func() {
		if d := qt.QFileDialog_GetExistingDirectory3(s.win.QWidget, "Save screenshots in", dir.Text()); d != "" {
			dir.SetText(d)
		}
	})
	fl.AddWidget(dir.QWidget)
	fl.AddWidget(browse.QWidget)

	section(l, "Saving",
		kit.NewRow("Save folder", "Empty uses ~/Pictures/Screenshots", folder).QWidget,
		kit.NewRow("Image format", "", s.segmented(&f.Format, []kit.Option{
			{Value: string(output.FormatPNG), Label: "PNG"}, {Value: string(output.FormatJPEG), Label: "JPEG"},
		}).QWidget).QWidget,
	)

	s.popupRow = kit.NewRow("Hide it after", "", s.numberSpin(&f.PopupSeconds, 0, 60, " s").QWidget)
	s.popupRow.SetIndent(true)
	section(l, "When you press Enter",
		kit.NewRow("Save to the folder", "", s.toggle(&f.Save).QWidget).QWidget,
		kit.NewRow("Copy to the clipboard", "", s.toggle(&f.Copy).QWidget).QWidget,
		kit.NewRow("Show Quick Access", "The popup in the corner with Copy, Save and Edit", s.toggle(&f.ShowPopup).QWidget).QWidget,
		s.popupRow.QWidget,
		kit.NewRow("Beautify area captures", "Applies the default Beautify style without opening the editor",
			s.toggle(&f.AutoBeautify).QWidget).QWidget,
	)
	l.AddStretch()
	return w
}

func (s *settingsUI) shortcutsPage() *qt.QWidget {
	f := &s.form
	w, l := page("Shortcuts", "Click a shortcut, then press the new keys. ✕ turns it off.")
	fields := []*string{&f.HotkeyArea, &f.HotkeyScreen, &f.HotkeyRecArea, &f.HotkeyRecScreen, &f.HotkeyOCR, &f.HotkeyHistory}
	subtitles := []string{"", "", "Press again while recording to stop", "", "Copies the text in an area", "Press again to close"}
	rows := make([]*qt.QWidget, len(fields))
	for i, v := range fields {
		edit := kit.NewShortcutEdit(toQtShortcut(*v))
		edit.OnChange(func(q string) { *v = fromQtShortcut(q); s.refresh() })
		row := kit.NewRow(shortcutNames[i], subtitles[i], edit.QWidget)
		s.shortcuts = append(s.shortcuts, edit)
		s.shortcutRow = append(s.shortcutRow, row)
		rows[i] = row.QWidget
	}
	section(l, "", rows...)
	if runtime.GOOS == "linux" {
		l.AddWidget(kit.Note("On Wayland your desktop may ask you to confirm new shortcuts.").QWidget)
	}
	l.AddStretch()
	return w
}

func (s *settingsUI) recordingPage() *qt.QWidget {
	f := &s.form
	w, l := page("Recording", "Screen recordings and the countdown before they start.")
	section(l, "",
		kit.NewRow("Format", "GIFs are made from the MP4 when you stop", s.segmented(&f.RecordFormat, []kit.Option{
			{Value: "mp4", Label: "MP4"}, {Value: "gif", Label: "GIF"},
		}).QWidget).QWidget,
		kit.NewRow("Countdown", "0 starts immediately", s.numberSpin(&f.CountdownSecs, 0, 10, " s").QWidget).QWidget,
	)
	var audio []*qt.QWidget
	if runtime.GOOS != "windows" { // Windows cannot record system audio
		audio = append(audio, kit.NewRow("System audio", "", s.toggle(&f.SystemAudio).QWidget).QWidget)
	}
	audio = append(audio, kit.NewRow("Microphone", "", s.toggle(&f.Microphone).QWidget).QWidget)
	section(l, "Audio", audio...)
	l.AddStretch()
	return w
}

func (s *settingsUI) ocrPage() *qt.QWidget {
	f := &s.form
	w, l := page("Text recognition", "Capture text copies what's written in an area. Needs tesseract.")
	langs := qt.NewQLineEdit3(f.OCRLanguages)
	langs.SetPlaceholderText("eng")
	langs.OnTextChanged(func(v string) { f.OCRLanguages = v; s.refresh() })
	section(l, "", kit.Column("Languages", nil, langs.QWidget))
	l.AddWidget(kit.Note("Tesseract language codes separated by spaces, such as eng deu. Each must be installed.").QWidget)
	l.AddStretch()
	return w
}

func (s *settingsUI) beautifyPage() *qt.QWidget {
	f := &s.form
	w, l := page("Beautify", "The default background and frame for beautified screenshots.")
	summary := qt.NewQLabel3(beautifySummary(*f))
	summary.SetWordWrap(true)
	var edit *qt.QWidget
	if s.opts.EditBeautify != nil {
		b := kit.Button("Edit…")
		b.OnClicked(func() {
			current, err := s.form.ToConfig(s.opts.Config)
			if err != nil {
				current = s.opts.Config
			}
			s.opts.EditBeautify(current.Beautify, func(b config.Beautify) {
				// The editor stored the table; take it into the form and
				// its saved state so Save neither undoes nor repeats it.
				s.opts.Config.Beautify = b
				fresh := FormFromConfig(s.opts.Config, s.opts.StartAtLogin)
				for _, form := range []*Form{&s.form, &s.initial} {
					form.BgString, form.Padding, form.CornerRadius = fresh.BgString, fresh.Padding, fresh.CornerRadius
					form.Shadow, form.Aspect = fresh.Shadow, fresh.Aspect
				}
				summary.SetText(beautifySummary(s.form))
				s.refresh()
			})
		})
		edit = b.QWidget
	}
	row := kit.NewRow("Default style", "", edit)
	section(l, "", row.QWidget, kit.Column("", nil, summary.QWidget))
	if edit != nil {
		l.AddWidget(kit.Note("Edit… opens the editor on a sample with Beautify on. Done there saves the style as the new default.").QWidget)
	}
	l.AddStretch()
	return w
}

func (s *settingsUI) generalPage() *qt.QWidget {
	f := &s.form
	w, l := page("General", "")
	section(l, "",
		kit.NewRow("Start recap-qt when I log in", "", s.toggle(&f.StartAtLogin).QWidget).QWidget,
		kit.NewRow("Capture backend", "Auto picks the best one for your desktop", s.segmented(&f.Backend, backendChoices()).QWidget).QWidget,
	)
	s.historySection(l)
	l.AddStretch()
	return w
}

// toggle is a switch bound to *v.
func (s *settingsUI) toggle(v *bool) *kit.Switch {
	sw := kit.NewSwitch(*v)
	sw.OnToggled(func(on bool) { *v = on; s.refresh() })
	return sw
}

// segmented is a segmented control bound to *v.
func (s *settingsUI) segmented(v *string, options []kit.Option) *kit.Segmented {
	seg := kit.NewSegmented(options, *v)
	seg.OnChange(func(val string) { *v = val; s.refresh() })
	return seg
}

// numberSpin is a whole-number spin box bound to the string field *v,
// with a unit suffix such as " s" (empty for none). A value that is not a
// number shows as lo.
func (s *settingsUI) numberSpin(v *string, lo, hi int, suffix string) *qt.QSpinBox {
	n, err := strconv.ParseFloat(strings.TrimSpace(*v), 64)
	if err != nil {
		n = float64(lo)
	}
	spin := kit.NewSpin(lo, hi, int(n+0.5), suffix)
	spin.OnValueChanged(func(n int) { *v = strconv.Itoa(n); s.refresh() })
	return spin
}

// refresh updates everything that depends on the form: dependent rows,
// shortcut problems, the status text and whether Save is enabled.
func (s *settingsUI) refresh() {
	if s.bar == nil { // still building
		return
	}
	if s.popupRow != nil {
		s.popupRow.SetDimmed(!s.form.ShowPopup)
	}
	if s.historyRow != nil {
		s.historyRow.SetDimmed(strings.TrimSpace(s.form.HistoryLimit) == "0")
	}
	values := []string{s.form.HotkeyArea, s.form.HotkeyScreen, s.form.HotkeyRecArea, s.form.HotkeyRecScreen, s.form.HotkeyOCR, s.form.HotkeyHistory}
	problems := shortcutProblems(values)
	for i, row := range s.shortcutRow {
		row.SetError(problems[i])
	}
	dirty := s.form != s.initial
	switch {
	case len(problems) > 0:
		s.status.SetText("Fix the shortcuts marked in red to save.")
	case dirty:
		s.status.SetText("● Unsaved changes")
	default:
		s.status.SetText("")
	}
	s.bar.Primary.SetEnabled(dirty && len(problems) == 0)
}

// apply validates and saves the form, reporting problems in the window.
func (s *settingsUI) apply() {
	cfg, err := s.form.ToConfig(s.opts.Config)
	if err != nil {
		s.status.SetText(err.Error())
		return
	}
	if err := config.Save(s.opts.Path, cfg); err != nil {
		s.status.SetText(err.Error())
		return
	}
	s.opts.Config = cfg
	if s.opts.OnSaved != nil {
		s.opts.OnSaved(cfg)
	}
	if s.form.StartAtLogin != s.opts.StartAtLogin {
		if err := autostart.Set(s.form.StartAtLogin); err != nil {
			// The config is saved; stay open so the user sees why the
			// autostart change did not apply.
			s.status.SetText(fmt.Sprintf("Settings saved, but start at login could not be changed: %v", err))
			return
		}
		s.opts.StartAtLogin = s.form.StartAtLogin
	}
	s.win.Close()
}

func backendChoices() []kit.Option {
	if runtime.GOOS == "windows" {
		return []kit.Option{{Value: "auto", Label: "Auto"}, {Value: "gdi", Label: "GDI"}}
	}
	return []kit.Option{
		{Value: "auto", Label: "Auto"},
		{Value: "kwin", Label: "KWin"},
		{Value: "portal", Label: "Portal"},
		{Value: "x11", Label: "X11"},
	}
}

// beautifySummary describes the form's Beautify style.
func beautifySummary(f Form) string {
	return fmt.Sprintf("Background: %s\nPadding: %s px · Corners: %s px · Shadow: %s · Aspect: %s",
		describeBackground(f.BgString), f.Padding, f.CornerRadius, onOff(f.Shadow), f.Aspect)
}

// describeBackground turns a [beautify] background string into words.
func describeBackground(bg string) string {
	kind, rest, _ := strings.Cut(strings.TrimSpace(bg), ":")
	switch kind {
	case "gradient":
		parts := strings.Split(rest, ",")
		if len(parts) == 3 {
			return fmt.Sprintf("gradient %s → %s at %s°", parts[0], parts[1], parts[2])
		}
		return "gradient"
	case "solid":
		return "solid " + rest
	case "image":
		return "image " + rest
	case "":
		return "default"
	default:
		return bg
	}
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
