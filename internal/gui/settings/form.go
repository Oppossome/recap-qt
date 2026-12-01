// Package settings is recap-qt's settings window.
package settings

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/output"
	"github.com/Oppossome/recap-qt/internal/platform/capture"
	"github.com/Oppossome/recap-qt/internal/platform/hotkey"
)

// Form is the editable state of the settings window: plain strings and
// bools that map to widgets, converted to a validated Config on save.
type Form struct {
	SaveDir         string
	Format          string
	PopupSeconds    string
	Save            bool
	Copy            bool
	ShowPopup       bool
	HotkeyArea      string
	HotkeyScreen    string
	HotkeyRecArea   string
	HotkeyRecScreen string
	HotkeyOCR       string
	HotkeyHistory   string
	// HistoryLimit is how many captures History keeps, as typed.
	HistoryLimit string
	// OCRLanguages are tesseract codes separated by spaces or commas.
	OCRLanguages  string
	AutoBeautify  bool
	BgString      string
	Padding       string
	CornerRadius  string
	Shadow        bool
	Aspect        string
	RecordFormat  string
	CountdownSecs string
	SystemAudio   bool
	Microphone    bool
	Backend       string
	StartAtLogin  bool
}

// FormFromConfig fills a form from cfg and the autostart state.
func FormFromConfig(cfg config.Config, startAtLogin bool) Form {
	return Form{
		SaveDir:         cfg.SaveDir,
		Format:          string(cfg.Format),
		PopupSeconds:    strconv.FormatFloat(cfg.PopupTimeout.Seconds(), 'f', -1, 64),
		Save:            cfg.AfterCapture.Save,
		Copy:            cfg.AfterCapture.Copy,
		ShowPopup:       cfg.AfterCapture.ShowPopup,
		HotkeyArea:      cfg.Hotkeys.CaptureArea,
		HotkeyScreen:    cfg.Hotkeys.CaptureScreen,
		HotkeyRecArea:   cfg.Hotkeys.RecordArea,
		HotkeyRecScreen: cfg.Hotkeys.RecordScreen,
		HotkeyOCR:       cfg.Hotkeys.OCR,
		HotkeyHistory:   cfg.Hotkeys.History,
		HistoryLimit:    strconv.Itoa(cfg.History.Limit),
		OCRLanguages:    strings.Join(cfg.OCR.Languages, " "),
		AutoBeautify:    cfg.AfterCapture.Beautify,
		BgString:        cfg.Beautify.Background,
		Padding:         strconv.Itoa(cfg.Beautify.Padding),
		CornerRadius:    strconv.Itoa(cfg.Beautify.CornerRadius),
		Shadow:          cfg.Beautify.Shadow,
		Aspect:          cfg.Beautify.Aspect,
		RecordFormat:    string(cfg.Recording.Format),
		CountdownSecs:   strconv.FormatFloat(cfg.Recording.Countdown.Seconds(), 'f', -1, 64),
		SystemAudio:     cfg.Recording.SystemAudio,
		Microphone:      cfg.Recording.Microphone,
		Backend:         string(cfg.Backend),
		StartAtLogin:    startAtLogin,
	}
}

// ToConfig converts the form into a validated config, starting from base
// so fields the window does not show are preserved. Hotkeys are stored in
// canonical form.
func (f Form) ToConfig(base config.Config) (config.Config, error) {
	cfg := base
	var errs []error

	cfg.SaveDir = strings.TrimSpace(f.SaveDir)
	if format, err := output.ParseFormat(f.Format); err != nil {
		errs = append(errs, err)
	} else {
		cfg.Format = format
	}
	if secs, err := strconv.ParseFloat(strings.TrimSpace(f.PopupSeconds), 64); err != nil {
		errs = append(errs, fmt.Errorf("popup timeout: %q is not a number of seconds", f.PopupSeconds))
	} else {
		cfg.PopupTimeout = config.Duration{Duration: time.Duration(secs * float64(time.Second))}
	}
	cfg.AfterCapture = config.AfterCapture{Save: f.Save, Copy: f.Copy, ShowPopup: f.ShowPopup, Beautify: f.AutoBeautify}
	for _, hk := range []struct {
		name string
		in   string
		dst  *string
	}{
		{"capture area hotkey", f.HotkeyArea, &cfg.Hotkeys.CaptureArea},
		{"capture screen hotkey", f.HotkeyScreen, &cfg.Hotkeys.CaptureScreen},
		{"record area hotkey", f.HotkeyRecArea, &cfg.Hotkeys.RecordArea},
		{"record screen hotkey", f.HotkeyRecScreen, &cfg.Hotkeys.RecordScreen},
		{"OCR hotkey", f.HotkeyOCR, &cfg.Hotkeys.OCR},
		{"history hotkey", f.HotkeyHistory, &cfg.Hotkeys.History},
	} {
		h, err := hotkey.Parse(hk.in)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", hk.name, err))
			continue
		}
		*hk.dst = h.String()
	}
	cfg.Recording.Format = config.RecordFormat(f.RecordFormat) // validated below
	cfg.Recording.SystemAudio, cfg.Recording.Microphone = f.SystemAudio, f.Microphone
	if secs, err := strconv.ParseFloat(strings.TrimSpace(f.CountdownSecs), 64); err != nil {
		errs = append(errs, fmt.Errorf("recording countdown: %q is not a number of seconds", f.CountdownSecs))
	} else {
		cfg.Recording.Countdown = config.Duration{Duration: time.Duration(secs * float64(time.Second))}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(f.HistoryLimit)); err != nil {
		errs = append(errs, fmt.Errorf("history: %q is not a whole number of captures", f.HistoryLimit))
	} else {
		cfg.History.Limit = n
	}
	cfg.OCR.Languages = strings.FieldsFunc(f.OCRLanguages, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
	errs = append(errs, f.beautify(&cfg.Beautify)...)
	if b, err := capture.ParseBackend(f.Backend); err != nil {
		errs = append(errs, err)
	} else {
		cfg.Backend = b
	}
	if len(errs) > 0 {
		return config.Config{}, errors.Join(errs...)
	}
	if err := cfg.Validate(); err != nil {
		return config.Config{}, err
	}
	return cfg, nil
}

// beautify fills the [beautify] table; the values are validated with the
// rest of the config.
func (f Form) beautify(b *config.Beautify) []error {
	var errs []error
	b.Background = strings.TrimSpace(f.BgString)
	b.Shadow = f.Shadow
	b.Aspect = f.Aspect
	if v, err := strconv.Atoi(strings.TrimSpace(f.Padding)); err != nil {
		errs = append(errs, fmt.Errorf("beautify padding: %q is not a whole number of pixels", f.Padding))
	} else {
		b.Padding = v
	}
	if v, err := strconv.Atoi(strings.TrimSpace(f.CornerRadius)); err != nil {
		errs = append(errs, fmt.Errorf("beautify corner radius: %q is not a whole number of pixels", f.CornerRadius))
	} else {
		b.CornerRadius = v
	}
	return errs
}
