// Package config loads, validates and saves recap-qt's settings, stored as
// TOML in the user's config directory.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/Oppossome/recap-qt/internal/beautify"
	"github.com/Oppossome/recap-qt/internal/history"
	"github.com/Oppossome/recap-qt/internal/output"
	"github.com/Oppossome/recap-qt/internal/platform/capture"
	"github.com/Oppossome/recap-qt/internal/platform/hotkey"
)

// Config is recap-qt's user configuration.
type Config struct {
	// SaveDir is where captures are saved; empty means ~/Pictures/Screenshots.
	// A leading "~/" is expanded.
	SaveDir string `toml:"save_dir"`
	// Format is the image format for saved captures.
	Format output.Format `toml:"format"`
	// PopupTimeout is how long the Quick Access popup stays open.
	PopupTimeout Duration `toml:"popup_timeout"`
	// Backend selects the capture backend.
	Backend capture.Backend `toml:"backend"`
	// AfterCapture is what committing a capture with Enter does.
	AfterCapture AfterCapture `toml:"after_capture"`
	// Hotkeys are the global shortcuts (empty disables one).
	Hotkeys Hotkeys `toml:"hotkeys"`
	// Recording configures screen recording.
	Recording Recording `toml:"recording"`
	// OCR configures text recognition.
	OCR OCR `toml:"ocr"`
	// Beautify is the background style for Beautify (and auto-beautify).
	Beautify Beautify `toml:"beautify"`
	// History is how many recent captures the History overlay keeps.
	History History `toml:"history"`
}

// AfterCapture configures what committing a capture does.
type AfterCapture struct {
	Save      bool `toml:"save"`
	Copy      bool `toml:"copy"`
	ShowPopup bool `toml:"show_popup"`
	// Beautify applies the stored [beautify] style to area captures
	// before they are saved, copied and shown.
	Beautify bool `toml:"beautify"`
}

// Hotkeys are the global shortcuts, written like "Ctrl+Shift+4".
type Hotkeys struct {
	CaptureArea   string `toml:"capture_area"`
	CaptureScreen string `toml:"capture_screen"`
	// RecordArea and RecordScreen start recording; pressing them again
	// while recording stops it.
	RecordArea   string `toml:"record_area"`
	RecordScreen string `toml:"record_screen"`
	// OCR selects an area and copies its text.
	OCR string `toml:"ocr"`
	// History opens and closes the History overlay.
	History string `toml:"history"`
}

// Duration is a time.Duration written as text ("10s") in TOML.
type Duration struct{ time.Duration }

// MarshalText implements encoding.TextMarshaler.
func (d Duration) MarshalText() ([]byte, error) { return []byte(d.String()), nil }

// UnmarshalText implements encoding.TextUnmarshaler.
func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", b, err)
	}
	d.Duration = v
	return nil
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Format:       output.FormatPNG,
		PopupTimeout: Duration{10 * time.Second},
		Backend:      capture.BackendAuto,
		AfterCapture: AfterCapture{Save: true, Copy: true, ShowPopup: true},
		Hotkeys:      Hotkeys{CaptureArea: "Print", CaptureScreen: "Shift+Print", RecordArea: "Ctrl+Print", History: "Shift+Super+H"},
		Recording:    Recording{Format: RecordMP4, FPS: 30, Cursor: true, Countdown: Duration{3 * time.Second}},
		OCR:          OCR{Languages: []string{"eng"}},
		Beautify:     BeautifyFromStyle(beautify.Default()),
		History:      History{Limit: 20},
	}
}

// Validate checks every field and returns all problems at once.
func (c Config) Validate() error {
	var errs []error
	if _, err := output.ParseFormat(string(c.Format)); err != nil {
		errs = append(errs, fmt.Errorf("format: %w", err))
	}
	if d := c.PopupTimeout.Duration; d < time.Second || d > 10*time.Minute {
		errs = append(errs, fmt.Errorf("popup_timeout: %v is outside 1s to 10m", d))
	}
	if _, err := capture.ParseBackend(string(c.Backend)); err != nil {
		errs = append(errs, fmt.Errorf("backend: %w", err))
	}
	if a := c.AfterCapture; !a.Save && !a.Copy && !a.ShowPopup {
		errs = append(errs, errors.New("after_capture: enable at least one of save, copy or show_popup, or captures are discarded"))
	}
	if c.SaveDir != "" {
		if dir, err := expandHome(c.SaveDir); err != nil {
			errs = append(errs, fmt.Errorf("save_dir: %w", err))
		} else if !filepath.IsAbs(dir) {
			errs = append(errs, fmt.Errorf("save_dir: %q must be an absolute path or start with ~/", c.SaveDir))
		}
	}
	errs = append(errs, c.Hotkeys.validate()...)
	errs = append(errs, c.Recording.validate()...)
	errs = append(errs, c.OCR.validate()...)
	if l := c.History.Limit; l < 0 || l > history.MaxLimit {
		errs = append(errs, fmt.Errorf("history.limit: %d is outside 0 to %d", l, history.MaxLimit))
	}
	if _, err := c.Beautify.Style(); err != nil {
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (h Hotkeys) validate() []error {
	var errs []error
	seen := map[string]string{}
	for name, s := range map[string]string{
		"capture_area": h.CaptureArea, "capture_screen": h.CaptureScreen,
		"record_area": h.RecordArea, "record_screen": h.RecordScreen,
		"ocr": h.OCR, "history": h.History,
	} {
		hk, err := hotkey.Parse(s)
		if err != nil {
			errs = append(errs, fmt.Errorf("hotkeys.%s: %w", name, err))
			continue
		}
		if hk.IsZero() {
			continue
		}
		if other, dup := seen[hk.String()]; dup {
			errs = append(errs, fmt.Errorf("hotkeys: %s is used by both %s and %s", hk, other, name))
		}
		seen[hk.String()] = name
	}
	return errs
}

// ResolvedSaveDir returns the absolute folder captures are saved to.
func (c Config) ResolvedSaveDir() (string, error) {
	if c.SaveDir == "" {
		return output.DefaultDir()
	}
	return expandHome(c.SaveDir)
}

func expandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("find home directory: %w", err)
	}
	return filepath.Join(home, strings.TrimPrefix(p, "~")), nil
}

// DefaultPath is the config file location: <user config dir>/recap-qt/config.toml.
func DefaultPath() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("find config directory: %w", err)
	}
	return filepath.Join(dir, "recap-qt", "config.toml"), nil
}

// Load reads the config at path. A missing file yields the defaults; keys
// absent from the file keep their default values. Unknown keys are an error
// so typos are not silently ignored.
func Load(path string) (Config, error) {
	cfg := Default()
	md, err := toml.DecodeFile(path, &cfg)
	if errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	if err != nil {
		return Config{}, fmt.Errorf("read config %s: %w", path, err)
	}
	if undecoded := md.Undecoded(); len(undecoded) > 0 {
		keys := make([]string, len(undecoded))
		for i, k := range undecoded {
			keys[i] = k.String()
		}
		return Config{}, fmt.Errorf("config %s: unknown keys: %s", path, strings.Join(keys, ", "))
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("config %s: %w", path, err)
	}
	return cfg, nil
}

// Save validates cfg and writes it to path atomically.
func Save(path string, cfg Config) error {
	if err := cfg.Validate(); err != nil {
		return fmt.Errorf("invalid config: %w", err)
	}
	var buf bytes.Buffer
	buf.WriteString("# recap-qt configuration. Edit here or in recap-qt's Settings window.\n\n")
	if err := toml.NewEncoder(&buf).Encode(cfg); err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.toml")
	if err != nil {
		return fmt.Errorf("write config: %w", err)
	}
	_, werr := tmp.Write(buf.Bytes())
	if err := errors.Join(werr, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write config: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("replace config: %w", err)
	}
	return nil
}

// RecordFormat is the file format for recordings.
type RecordFormat string

// Recording formats.
const (
	RecordMP4 RecordFormat = "mp4"
	RecordGIF RecordFormat = "gif"
)

// Recording configures screen recording.
type Recording struct {
	// Format is mp4 or gif (GIFs are converted from an MP4 recording).
	Format RecordFormat `toml:"format"`
	// FPS is the capture frame rate.
	FPS int `toml:"fps"`
	// Cursor records the mouse pointer.
	Cursor bool `toml:"cursor"`
	// SystemAudio records what the computer plays (Linux only).
	SystemAudio bool `toml:"system_audio"`
	// Microphone records the default microphone.
	Microphone bool `toml:"microphone"`
	// Countdown before recording starts (0 to start immediately).
	Countdown Duration `toml:"countdown"`
}

func (r Recording) validate() []error {
	var errs []error
	if r.Format != RecordMP4 && r.Format != RecordGIF {
		errs = append(errs, fmt.Errorf("recording.format: %q is not mp4 or gif", r.Format))
	}
	if r.FPS < 1 || r.FPS > 60 {
		errs = append(errs, fmt.Errorf("recording.fps: %d is outside 1 to 60", r.FPS))
	}
	if d := r.Countdown.Duration; d < 0 || d > 10*time.Second {
		errs = append(errs, fmt.Errorf("recording.countdown: %v is outside 0s to 10s", d))
	}
	return errs
}

// OCR configures text recognition.
type OCR struct {
	// Languages are tesseract language codes; each must be installed.
	Languages []string `toml:"languages"`
}

func (o OCR) validate() []error {
	if len(o.Languages) == 0 {
		return []error{errors.New("ocr.languages: list at least one tesseract language, e.g. [\"eng\"]")}
	}
	var errs []error
	for _, l := range o.Languages {
		if !validLanguageCode(l) {
			errs = append(errs, fmt.Errorf("ocr.languages: %q is not a tesseract language code", l))
		}
	}
	return errs
}

// validLanguageCode accepts codes like "eng", "chi_sim" or "script/Latin".
func validLanguageCode(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '/' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

// Beautify is the [beautify] table: the style Beautify starts from, and
// whether the editor starts with Beautify switched on.
type Beautify struct {
	// Enabled is whether the editor frames the screenshot. It is the
	// state the user last left the editor's Beautify switch in; a config
	// without the key keeps the default, on.
	Enabled bool `toml:"enabled"`
	// Background is solid:#RRGGBB, gradient:#from,#to,angle or image:/path.
	Background   string `toml:"background"`
	Padding      int    `toml:"padding"`
	CornerRadius int    `toml:"corner_radius"`
	Shadow       bool   `toml:"shadow"`
	// Aspect is auto, 16:9, 4:3 or 1:1.
	Aspect string `toml:"aspect"`
}

// Style converts the table into a validated style.
func (b Beautify) Style() (beautify.Style, error) {
	bg, err := beautify.ParseBackground(b.Background)
	if err != nil {
		return beautify.Style{}, fmt.Errorf("beautify.%w", err)
	}
	aspect, err := beautify.ParseAspect(b.Aspect)
	if err != nil {
		return beautify.Style{}, fmt.Errorf("beautify.%w", err)
	}
	s := beautify.Style{Background: bg, Padding: b.Padding, CornerRadius: b.CornerRadius, Aspect: aspect}
	if b.Shadow {
		s.Shadow = beautify.DefaultShadow
	}
	if err := s.Validate(); err != nil {
		return beautify.Style{}, fmt.Errorf("beautify: %w", err)
	}
	return s, nil
}

// BeautifyFromStyle stores s as a [beautify] table with Beautify enabled.
// The table records only whether there is a shadow, so any shadow becomes
// the default one.
func BeautifyFromStyle(s beautify.Style) Beautify {
	return Beautify{
		Enabled:      true,
		Background:   s.Background.String(),
		Padding:      s.Padding,
		CornerRadius: s.CornerRadius,
		Shadow:       !s.Shadow.IsZero(),
		Aspect:       string(s.Aspect),
	}
}

// History is the [history] table.
type History struct {
	// Limit is how many captures are kept, newest first; 0 turns History
	// off.
	Limit int `toml:"limit"`
}
