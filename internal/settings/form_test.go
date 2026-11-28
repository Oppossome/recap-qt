package settings

import (
	"strings"
	"testing"
	"time"

	"github.com/Oppossome/goshot/internal/config"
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
	if err != nil || got != cfg {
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
