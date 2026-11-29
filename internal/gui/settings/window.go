package settings

import (
	"context"
	"fmt"
	"runtime"

	"github.com/diamondburned/gotk4/pkg/gtk/v4"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/gui/ui"
	"github.com/Oppossome/goshot/internal/output"
	"github.com/Oppossome/goshot/internal/platform/autostart"
	"github.com/Oppossome/goshot/internal/platform/hotkey"
)

// WindowTitle identifies the settings window.
const WindowTitle = "goshot settings"

// Options configures the settings window.
type Options struct {
	// Path is the config file to write.
	Path   string
	Config config.Config
	// StartAtLogin is the current autostart state.
	StartAtLogin bool
	// OnSaved is called after a successful save with the new config.
	OnSaved func(config.Config)
}

// Show opens the settings window and blocks until it is closed.
func Show(ctx context.Context, opts Options) error {
	w := ui.Call(func() *ui.Window { return newSettingsUI(opts).win })
	w.Wait(ctx)
	return nil
}

// settingsUI binds GTK widgets to a Form; every widget writes its field on
// change, so form is always current.
type settingsUI struct {
	win  *ui.Window
	opts Options
	form Form

	errLabel *gtk.Label
}

func newSettingsUI(opts Options) *settingsUI {
	s := &settingsUI{opts: opts, form: FormFromConfig(opts.Config, opts.StartAtLogin)}
	s.win = ui.NewWindow(ui.WindowOptions{Title: WindowTitle, Width: 560, Height: 700, MinWidth: 460, MinHeight: 420})

	f := &s.form
	content := gtk.NewBox(gtk.OrientationVertical, 0)
	content.SetMarginStart(24)
	content.SetMarginEnd(24)
	content.SetMarginBottom(16)
	for _, w := range []gtk.Widgetter{
		ui.Heading("Saving"),
		field("Save folder", "Leave empty for ~/Pictures/Screenshots", entry(&f.SaveDir, "~/Pictures/Screenshots", nil)),
		field("Image format", "", radios(&f.Format, [][2]string{{string(output.FormatPNG), "PNG"}, {string(output.FormatJPEG), "JPEG"}})),
		ui.Heading("After capture (Enter)"),
		check(&f.Save, "Save to the folder"),
		check(&f.Copy, "Copy to the clipboard"),
		check(&f.ShowPopup, "Show the Quick Access popup"),
		check(&f.AutoBeautify, "Beautify area captures (background below)"),
		field("Popup timeout (seconds)", "", entry(&f.PopupSeconds, "10", nil)),
		ui.Heading("Hotkeys"),
		field("Capture area", "e.g. Print or Ctrl+Shift+4; empty disables", entry(&f.HotkeyArea, "Print", hotkeyError)),
		field("Capture screen", "", entry(&f.HotkeyScreen, "Shift+Print", hotkeyError)),
		field("Record area", "press again while recording to stop", entry(&f.HotkeyRecArea, "Ctrl+Print", hotkeyError)),
		field("Record screen", "", entry(&f.HotkeyRecScreen, "", hotkeyError)),
		field("Capture text (OCR)", "", entry(&f.HotkeyOCR, "", hotkeyError)),
		ui.Heading("Recording"),
		field("Format", "GIFs are converted from the MP4 when you stop", radios(&f.RecordFormat, [][2]string{{"mp4", "MP4"}, {"gif", "GIF"}})),
		field("Countdown (seconds)", "0 starts immediately", entry(&f.CountdownSecs, "3", nil)),
		audioChecks(f),
		ui.Heading("Text recognition (OCR)"),
		field("Languages", "tesseract codes, e.g. eng deu; each must be installed", entry(&f.OCRLanguages, "eng", nil)),
		ui.Heading("Beautify"),
		field("Background", "solid:#RRGGBB, gradient:#from,#to,angle or image:/path", entry(&f.BgString, "gradient:#5b8def,#a855f7,135", nil)),
		field("Padding (px)", "", entry(&f.Padding, "64", nil)),
		field("Corner radius (px)", "", entry(&f.CornerRadius, "12", nil)),
		check(&f.Shadow, "Drop shadow"),
		field("Aspect ratio", "", radios(&f.Aspect, [][2]string{{"auto", "Auto"}, {"16:9", "16:9"}, {"4:3", "4:3"}, {"1:1", "1:1"}})),
		ui.Heading("General"),
		check(&f.StartAtLogin, "Start goshot when I log in"),
		field("Capture backend", "auto picks the best one for your desktop", radios(&f.Backend, backendChoices())),
	} {
		content.Append(w)
	}

	scroll := gtk.NewScrolledWindow()
	scroll.SetPolicy(gtk.PolicyNever, gtk.PolicyAutomatic)
	scroll.SetVExpand(true)
	scroll.SetChild(content)

	root := gtk.NewBox(gtk.OrientationVertical, 0)
	root.Append(scroll)
	root.Append(gtk.NewSeparator(gtk.OrientationHorizontal))
	root.Append(s.footer())
	s.win.SetChild(root)
	s.win.Present()
	return s
}

// apply validates and saves the form, reporting problems in the window.
func (s *settingsUI) apply() {
	cfg, err := s.form.ToConfig(s.opts.Config)
	if err != nil {
		s.showError(err.Error())
		return
	}
	if err := config.Save(s.opts.Path, cfg); err != nil {
		s.showError(err.Error())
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
			s.showError(fmt.Sprintf("Settings saved, but start at login could not be changed: %v", err))
			return
		}
		s.opts.StartAtLogin = s.form.StartAtLogin
	}
	s.win.Close()
}

func (s *settingsUI) showError(text string) {
	s.errLabel.SetText(text)
	s.errLabel.SetVisible(text != "")
}

func (s *settingsUI) footer() gtk.Widgetter {
	s.errLabel = gtk.NewLabel("")
	s.errLabel.AddCSSClass("error")
	s.errLabel.SetWrap(true)
	s.errLabel.SetXAlign(0)
	s.errLabel.SetVisible(false)

	cancel := gtk.NewButtonWithLabel("Cancel")
	cancel.ConnectClicked(s.win.Close)
	save := gtk.NewButtonWithLabel("Save")
	save.AddCSSClass("suggested-action")
	save.ConnectClicked(s.apply)
	s.win.SetDefaultWidget(save)

	buttons := gtk.NewBox(gtk.OrientationHorizontal, 8)
	buttons.SetHAlign(gtk.AlignEnd)
	buttons.Append(cancel)
	buttons.Append(save)

	box := gtk.NewBox(gtk.OrientationVertical, 10)
	ui.SetMargins(&box.Widget, 16)
	box.Append(s.errLabel)
	box.Append(buttons)
	return box
}

func hotkeyError(text string) string {
	if _, err := hotkey.Parse(text); err != nil {
		return err.Error()
	}
	return ""
}

func backendChoices() [][2]string {
	if runtime.GOOS == "windows" {
		return [][2]string{{"auto", "Auto"}, {"gdi", "GDI"}}
	}
	return [][2]string{{"auto", "Auto"}, {"kwin", "KWin"}, {"portal", "Portal"}, {"x11", "X11"}}
}

// field lays out a label, an optional hint and a control.
func field(label, hint string, control gtk.Widgetter) gtk.Widgetter {
	box := gtk.NewBox(gtk.OrientationVertical, 2)
	box.SetMarginTop(6)
	box.SetMarginBottom(6)
	l := gtk.NewLabel(label)
	l.SetXAlign(0)
	box.Append(l)
	if hint != "" {
		h := gtk.NewLabel(hint)
		h.AddCSSClass("muted")
		h.AddCSSClass("caption")
		h.SetXAlign(0)
		h.SetWrap(true)
		box.Append(h)
	}
	box.Append(control)
	return box
}

// entry is a single-line text field bound to *v. validate, when set,
// returns an error message shown under the field.
func entry(v *string, placeholder string, validate func(string) string) gtk.Widgetter {
	e := gtk.NewEntry()
	e.SetText(*v)
	e.SetPlaceholderText(placeholder)
	e.SetMarginTop(4)
	box := gtk.NewBox(gtk.OrientationVertical, 4)
	box.Append(e)
	if validate == nil {
		e.ConnectChanged(func() { *v = e.Text() })
		return box
	}
	errLabel := gtk.NewLabel("")
	errLabel.AddCSSClass("error")
	errLabel.SetXAlign(0)
	box.Append(errLabel)
	update := func() {
		*v = e.Text()
		msg := validate(*v)
		errLabel.SetText(msg)
		errLabel.SetVisible(msg != "")
		if msg != "" {
			e.AddCSSClass("error")
		} else {
			e.RemoveCSSClass("error")
		}
	}
	e.ConnectChanged(update)
	update()
	return box
}

// radios is a row of mutually exclusive choices bound to *v; each choice is
// {value, label}.
func radios(v *string, choices [][2]string) gtk.Widgetter {
	box := gtk.NewBox(gtk.OrientationHorizontal, 16)
	box.SetMarginTop(4)
	var group *gtk.CheckButton
	for _, c := range choices {
		rb := gtk.NewCheckButtonWithLabel(c[1])
		if group != nil {
			rb.SetGroup(group)
		} else {
			group = rb
		}
		rb.SetActive(*v == c[0])
		rb.ConnectToggled(func() {
			if rb.Active() {
				*v = c[0]
			}
		})
		box.Append(rb)
	}
	return box
}

func check(v *bool, label string) gtk.Widgetter {
	cb := gtk.NewCheckButtonWithLabel(label)
	cb.SetActive(*v)
	cb.SetMarginTop(2)
	cb.SetMarginBottom(2)
	cb.ConnectToggled(func() { *v = cb.Active() })
	return cb
}

// audioChecks are the default audio sources for recordings; the capture
// screen's toggles change them. Windows cannot record system audio.
func audioChecks(f *Form) gtk.Widgetter {
	mic := check(&f.Microphone, "Record the microphone")
	if runtime.GOOS == "windows" {
		return mic
	}
	box := gtk.NewBox(gtk.OrientationVertical, 0)
	box.Append(check(&f.SystemAudio, "Record system audio"))
	box.Append(mic)
	return box
}
