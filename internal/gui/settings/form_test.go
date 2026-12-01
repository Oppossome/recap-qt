package settings

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Oppossome/recap-qt/internal/config"
)

func TestFormRoundTrip(t *testing.T) {
	cfg := config.Default()
	cfg.SaveDir = "~/Shots"
	cfg.PopupTimeout = config.Duration{Duration: 2500 * time.Millisecond}
	f := FormFromConfig(cfg, true)
	if f.PopupSeconds != "2.5" || !f.StartAtLogin {
		t.Fatalf("form = %+v", f)
	}
	got, err := f.ToConfig(config.Default())
	if err != nil || !reflect.DeepEqual(got, cfg) {
		t.Fatalf("round trip: %+v, %v", got, err)
	}
}

func TestFormCanonicalisesHotkeys(t *testing.T) {
	f := FormFromConfig(config.Default(), false)
	f.HotkeyArea = "shift + ctrl + 4"
	f.HotkeyScreen = ""
	cfg, err := f.ToConfig(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Hotkeys.CaptureArea != "Ctrl+Shift+4" || cfg.Hotkeys.CaptureScreen != "" {
		t.Fatalf("hotkeys = %+v", cfg.Hotkeys)
	}
}

func TestFormReportsAllErrors(t *testing.T) {
	f := FormFromConfig(config.Default(), false)
	f.PopupSeconds = "soon"
	f.HotkeyArea = "Hyper+Q"
	f.Format = "gif"
	_, err := f.ToConfig(config.Default())
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{"popup timeout", "capture area hotkey", "gif"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q should mention %q", err, want)
		}
	}
}

func TestFormRunsConfigValidation(t *testing.T) {
	f := FormFromConfig(config.Default(), false)
	f.PopupSeconds = "0.1" // below the 1s minimum
	if _, err := f.ToConfig(config.Default()); err == nil || !strings.Contains(err.Error(), "popup_timeout") {
		t.Fatalf("err = %v", err)
	}
}

func TestFormRecordingSettings(t *testing.T) {
	f := FormFromConfig(config.Default(), false)
	if f.RecordFormat != "mp4" || f.CountdownSecs != "3" || f.HotkeyRecArea != "Ctrl+Print" {
		t.Fatalf("form = %+v", f)
	}
	f.RecordFormat, f.CountdownSecs, f.HotkeyRecScreen = "gif", "0", "ctrl+shift+print"
	cfg, err := f.ToConfig(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Recording.Format != config.RecordGIF || cfg.Recording.Countdown.Duration != 0 || cfg.Hotkeys.RecordScreen != "Ctrl+Shift+Print" {
		t.Fatalf("cfg = %+v", cfg)
	}
	f.RecordFormat = "avi"
	if _, err := f.ToConfig(config.Default()); err == nil {
		t.Fatal("bad recording format: expected error")
	}
}

func TestFormOCRAndBeautifySettings(t *testing.T) {
	f := FormFromConfig(config.Default(), false)
	if f.OCRLanguages != "eng" || f.Padding != "64" || f.Aspect != "auto" || !f.Shadow {
		t.Fatalf("form = %+v", f)
	}
	f.OCRLanguages = "eng, deu  chi_sim"
	f.HotkeyOCR = "alt+print"
	f.AutoBeautify = true
	f.BgString, f.Padding, f.CornerRadius, f.Shadow, f.Aspect = "solid:#101010", "32", "0", false, "1:1"
	cfg, err := f.ToConfig(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	// The settings window does not show the editor's Beautify switch; it keeps the stored state.
	want := config.Beautify{Enabled: true, Background: "solid:#101010", Padding: 32, CornerRadius: 0, Shadow: false, Aspect: "1:1"}
	if !reflect.DeepEqual(cfg.OCR.Languages, []string{"eng", "deu", "chi_sim"}) || cfg.Hotkeys.OCR != "Alt+Print" ||
		!cfg.AfterCapture.Beautify || cfg.Beautify != want {
		t.Fatalf("cfg = %+v", cfg)
	}
	f.Padding = "lots"
	if _, err := f.ToConfig(config.Default()); err == nil || !strings.Contains(err.Error(), "beautify padding") {
		t.Errorf("bad padding: %v", err)
	}
	f.Padding, f.BgString, f.OCRLanguages = "8", "plaid", ""
	_, err = f.ToConfig(config.Default())
	for _, w := range []string{"background", "ocr.languages"} {
		if err == nil || !strings.Contains(err.Error(), w) {
			t.Errorf("error %v should mention %q", err, w)
		}
	}
}

func TestFormAudioSettings(t *testing.T) {
	f := FormFromConfig(config.Default(), false)
	if f.SystemAudio || f.Microphone {
		t.Fatalf("audio should be off by default: %+v", f)
	}
	f.SystemAudio, f.Microphone = true, true
	cfg, err := f.ToConfig(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Recording.SystemAudio || !cfg.Recording.Microphone {
		t.Fatalf("recording = %+v", cfg.Recording)
	}
}

func TestFormHistorySettings(t *testing.T) {
	f := FormFromConfig(config.Default(), false)
	if f.HistoryLimit != "20" || f.HotkeyHistory != "Shift+Super+H" {
		t.Fatalf("form = %+v", f)
	}
	f.HistoryLimit, f.HotkeyHistory = "0", "ctrl+alt+h"
	cfg, err := f.ToConfig(config.Default())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.History.Limit != 0 || cfg.Hotkeys.History != "Ctrl+Alt+H" {
		t.Fatalf("cfg = %+v / %+v", cfg.History, cfg.Hotkeys)
	}
	for _, bad := range []string{"many", "101"} {
		f.HistoryLimit = bad
		if _, err := f.ToConfig(config.Default()); err == nil || !strings.Contains(err.Error(), "history") {
			t.Errorf("limit %q: err = %v", bad, err)
		}
	}
}

func TestUsageText(t *testing.T) {
	for _, tc := range []struct {
		count int
		bytes int64
		want  string
	}{
		{0, 0, "Nothing stored"},
		{1, 184 << 10, "1 capture · 184 KB"},
		{14, 38 << 20, "14 captures · 38.0 MB"},
	} {
		if got := usageText(tc.count, tc.bytes); got != tc.want {
			t.Errorf("usageText(%d, %d) = %q, want %q", tc.count, tc.bytes, got, tc.want)
		}
	}
}
