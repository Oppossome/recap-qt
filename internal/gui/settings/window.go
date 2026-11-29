package settings

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"runtime"

	"gioui.org/app"
	"gioui.org/io/system"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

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
	w := new(app.Window)
	w.Option(app.Title(WindowTitle), app.Size(560, 700), app.MinSize(460, 420))
	stop := context.AfterFunc(ctx, w.Invalidate)
	defer stop()

	s := newSettingsUI(opts)
	var (
		ops     op.Ops
		closing bool
	)
	for {
		switch e := w.Event().(type) {
		case app.DestroyEvent:
			if e.Err != nil {
				return fmt.Errorf("settings window: %w", e.Err)
			}
			return nil
		case app.FrameEvent:
			gtx := app.NewContext(&ops, e)
			s.layout(gtx)
			e.Frame(gtx.Ops)
			if (s.done || ctx.Err() != nil) && !closing {
				closing = true
				w.Perform(system.ActionClose)
			}
		}
	}
}

type settingsUI struct {
	th   *material.Theme
	opts Options

	saveDir, popupSecs, hkArea, hkScreen widget.Editor
	hkRecArea, hkRecScreen, countdown    widget.Editor
	hkOCR, ocrLangs, bgString            widget.Editor
	padding, radius                      widget.Editor
	aspect                               widget.Enum
	autoBeautify, shadow                 widget.Bool
	recFormat                            widget.Enum
	format, backend                      widget.Enum
	save, copy, popup, login             widget.Bool
	systemAudio, mic                     widget.Bool
	saveBtn, cancelBtn                   widget.Clickable
	list                                 widget.List

	errText string
	done    bool
}

func newSettingsUI(opts Options) *settingsUI {
	s := &settingsUI{th: ui.NewTheme(), opts: opts}
	s.list.Axis = layout.Vertical
	f := FormFromConfig(opts.Config, opts.StartAtLogin)
	for _, ed := range []*widget.Editor{&s.saveDir, &s.popupSecs, &s.hkArea, &s.hkScreen, &s.hkRecArea, &s.hkRecScreen, &s.countdown, &s.hkOCR, &s.ocrLangs, &s.bgString, &s.padding, &s.radius} {
		ed.SingleLine = true
	}
	s.saveDir.SetText(f.SaveDir)
	s.popupSecs.SetText(f.PopupSeconds)
	s.hkArea.SetText(f.HotkeyArea)
	s.hkScreen.SetText(f.HotkeyScreen)
	s.hkRecArea.SetText(f.HotkeyRecArea)
	s.hkRecScreen.SetText(f.HotkeyRecScreen)
	s.countdown.SetText(f.CountdownSecs)
	s.hkOCR.SetText(f.HotkeyOCR)
	s.ocrLangs.SetText(f.OCRLanguages)
	s.bgString.SetText(f.BgString)
	s.padding.SetText(f.Padding)
	s.radius.SetText(f.CornerRadius)
	s.aspect.Value = f.Aspect
	s.autoBeautify.Value, s.shadow.Value = f.AutoBeautify, f.Shadow
	s.recFormat.Value = f.RecordFormat
	s.systemAudio.Value, s.mic.Value = f.SystemAudio, f.Microphone
	s.format.Value = f.Format
	s.backend.Value = f.Backend
	s.save.Value, s.copy.Value, s.popup.Value, s.login.Value = f.Save, f.Copy, f.ShowPopup, f.StartAtLogin
	return s
}

func (s *settingsUI) form() Form {
	return Form{
		SaveDir:         s.saveDir.Text(),
		Format:          s.format.Value,
		PopupSeconds:    s.popupSecs.Text(),
		Save:            s.save.Value,
		Copy:            s.copy.Value,
		ShowPopup:       s.popup.Value,
		HotkeyArea:      s.hkArea.Text(),
		HotkeyScreen:    s.hkScreen.Text(),
		HotkeyRecArea:   s.hkRecArea.Text(),
		HotkeyRecScreen: s.hkRecScreen.Text(),
		HotkeyOCR:       s.hkOCR.Text(),
		OCRLanguages:    s.ocrLangs.Text(),
		AutoBeautify:    s.autoBeautify.Value,
		BgString:        s.bgString.Text(),
		Padding:         s.padding.Text(),
		CornerRadius:    s.radius.Text(),
		Shadow:          s.shadow.Value,
		Aspect:          s.aspect.Value,
		RecordFormat:    s.recFormat.Value,
		CountdownSecs:   s.countdown.Text(),
		SystemAudio:     s.systemAudio.Value,
		Microphone:      s.mic.Value,
		Backend:         s.backend.Value,
		StartAtLogin:    s.login.Value,
	}
}

// apply validates and saves the form, reporting problems in the window.
func (s *settingsUI) apply() {
	f := s.form()
	cfg, err := f.ToConfig(s.opts.Config)
	if err != nil {
		s.errText = err.Error()
		return
	}
	if err := config.Save(s.opts.Path, cfg); err != nil {
		s.errText = err.Error()
		return
	}
	s.opts.Config = cfg
	if s.opts.OnSaved != nil {
		s.opts.OnSaved(cfg)
	}
	if f.StartAtLogin != s.opts.StartAtLogin {
		if err := autostart.Set(f.StartAtLogin); err != nil {
			// The config is saved; stay open so the user sees why the
			// autostart change did not apply.
			s.errText = fmt.Sprintf("Settings saved, but start at login could not be changed: %v", err)
			return
		}
		s.opts.StartAtLogin = f.StartAtLogin
	}
	s.done = true
}

var (
	errorColor   = color.NRGBA{R: 0xff, G: 0x6b, B: 0x60, A: 0xff}
	fieldBg      = color.NRGBA{R: 0x2a, G: 0x2d, B: 0x33, A: 0xff}
	fieldBorder  = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x22}
	headingColor = color.NRGBA{R: 0x8f, G: 0xb8, B: 0xff, A: 0xff}
	windowBg     = color.NRGBA{R: 0x1f, G: 0x21, B: 0x26, A: 0xff}
)

func (s *settingsUI) layout(gtx layout.Context) {
	if s.saveBtn.Clicked(gtx) {
		s.apply()
	}
	if s.cancelBtn.Clicked(gtx) {
		s.done = true
	}
	paint.FillShape(gtx.Ops, windowBg, clip.Rect{Max: gtx.Constraints.Max}.Op())

	sections := []layout.Widget{
		s.heading("Saving"),
		s.field("Save folder", "Leave empty for ~/Pictures/Screenshots", s.editor(&s.saveDir, "~/Pictures/Screenshots", "")),
		s.field("Image format", "", s.radios(&s.format, [][2]string{{string(output.FormatPNG), "PNG"}, {string(output.FormatJPEG), "JPEG"}})),
		s.heading("After capture (Enter)"),
		s.check(&s.save, "Save to the folder"),
		s.check(&s.copy, "Copy to the clipboard"),
		s.check(&s.popup, "Show the Quick Access popup"),
		s.check(&s.autoBeautify, "Beautify area captures (background below)"),
		s.field("Popup timeout (seconds)", "", s.editor(&s.popupSecs, "10", "")),
		s.heading("Hotkeys"),
		s.field("Capture area", "e.g. Print or Ctrl+Shift+4; empty disables", s.editor(&s.hkArea, "Print", hotkeyError(s.hkArea.Text()))),
		s.field("Capture screen", "", s.editor(&s.hkScreen, "Shift+Print", hotkeyError(s.hkScreen.Text()))),
		s.field("Record area", "press again while recording to stop", s.editor(&s.hkRecArea, "Ctrl+Print", hotkeyError(s.hkRecArea.Text()))),
		s.field("Record screen", "", s.editor(&s.hkRecScreen, "", hotkeyError(s.hkRecScreen.Text()))),
		s.field("Capture text (OCR)", "", s.editor(&s.hkOCR, "", hotkeyError(s.hkOCR.Text()))),
		s.heading("Recording"),
		s.field("Format", "GIFs are converted from the MP4 when you stop", s.radios(&s.recFormat, [][2]string{{"mp4", "MP4"}, {"gif", "GIF"}})),
		s.field("Countdown (seconds)", "0 starts immediately", s.editor(&s.countdown, "3", "")),
		s.audioChecks(),
		s.heading("Text recognition (OCR)"),
		s.field("Languages", "tesseract codes, e.g. eng deu; each must be installed", s.editor(&s.ocrLangs, "eng", "")),
		s.heading("Beautify"),
		s.field("Background", "solid:#RRGGBB, gradient:#from,#to,angle or image:/path", s.editor(&s.bgString, "gradient:#5b8def,#a855f7,135", "")),
		s.field("Padding (px)", "", s.editor(&s.padding, "64", "")),
		s.field("Corner radius (px)", "", s.editor(&s.radius, "12", "")),
		s.check(&s.shadow, "Drop shadow"),
		s.field("Aspect ratio", "", s.radios(&s.aspect, [][2]string{{"auto", "Auto"}, {"16:9", "16:9"}, {"4:3", "4:3"}, {"1:1", "1:1"}})),
		s.heading("General"),
		s.check(&s.login, "Start goshot when I log in"),
		s.field("Capture backend", "auto picks the best one for your desktop", s.radios(&s.backend, backendChoices())),
	}

	layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return material.List(s.th, &s.list).Layout(gtx, len(sections), func(gtx layout.Context, i int) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(24), Right: unit.Dp(24)}.Layout(gtx, sections[i])
			})
		}),
		layout.Rigid(s.footer),
	)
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

func (s *settingsUI) heading(text string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(20), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			l := material.Label(s.th, unit.Sp(15), text)
			l.Color = headingColor
			return l.Layout(gtx)
		})
	}
}

// field lays out a label, an optional hint and a control.
func (s *settingsUI) field(label, hint string, control layout.Widget) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			children := []layout.FlexChild{
				layout.Rigid(material.Body2(s.th, label).Layout),
			}
			if hint != "" {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					l := material.Caption(s.th, hint)
					l.Color = ui.TextMuted
					return l.Layout(gtx)
				}))
			}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, control)
			}))
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
		})
	}
}

// editor draws a bordered single-line text field with an optional error.
func (s *settingsUI) editor(ed *widget.Editor, hint, errText string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				macro := op.Record(gtx.Ops)
				dims := layout.UniformInset(unit.Dp(8)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					e := material.Editor(s.th, ed, hint)
					e.HintColor = ui.TextMuted
					return e.Layout(gtx)
				})
				call := macro.Stop()
				r := image.Rectangle{Max: image.Pt(gtx.Constraints.Max.X, dims.Size.Y)}
				border := fieldBorder
				if errText != "" {
					border = errorColor
				} else if gtx.Focused(ed) {
					border = ui.Accent
				}
				ui.FillRRect(gtx.Ops, r, gtx.Dp(6), fieldBg)
				paint.FillShape(gtx.Ops, border, clip.Stroke{Path: clip.UniformRRect(r, gtx.Dp(6)).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}.Op())
				call.Add(gtx.Ops)
				return layout.Dimensions{Size: r.Max}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if errText == "" {
					return layout.Dimensions{}
				}
				l := material.Caption(s.th, errText)
				l.Color = errorColor
				return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, l.Layout)
			}),
		)
	}
}

func (s *settingsUI) radios(enum *widget.Enum, choices [][2]string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, len(choices))
		for i, c := range choices {
			children[i] = layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				rb := material.RadioButton(s.th, enum, c[0], c[1])
				rb.IconColor = ui.Accent
				return layout.Inset{Right: unit.Dp(16)}.Layout(gtx, rb.Layout)
			})
		}
		return layout.Flex{}.Layout(gtx, children...)
	}
}

func (s *settingsUI) check(b *widget.Bool, label string) layout.Widget {
	return func(gtx layout.Context) layout.Dimensions {
		cb := material.CheckBox(s.th, b, label)
		cb.IconColor = ui.Accent
		return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, cb.Layout)
	}
}

func (s *settingsUI) footer(gtx layout.Context) layout.Dimensions {
	ui.FillRect(gtx.Ops, image.Rect(0, 0, gtx.Constraints.Max.X, max(1, gtx.Dp(1))), fieldBorder)
	return layout.UniformInset(unit.Dp(16)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if s.errText == "" {
					return layout.Dimensions{}
				}
				l := material.Body2(s.th, s.errText)
				l.Color = errorColor
				return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, l.Layout)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Spacing: layout.SpaceStart}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						b := material.Button(s.th, &s.cancelBtn, "Cancel")
						b.Background = fieldBg
						return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, b.Layout)
					}),
					layout.Rigid(material.Button(s.th, &s.saveBtn, "Save").Layout),
				)
			}),
		)
	})
}

// audioChecks are the default audio sources for recordings; the capture
// screen's toggles change them. Windows cannot record system audio.
func (s *settingsUI) audioChecks() layout.Widget {
	mic := s.check(&s.mic, "Record the microphone")
	if runtime.GOOS == "windows" {
		return mic
	}
	system := s.check(&s.systemAudio, "Record system audio")
	return func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, layout.Rigid(system), layout.Rigid(mic))
	}
}
