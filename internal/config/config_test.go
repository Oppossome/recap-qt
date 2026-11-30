package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestDefaultIsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil || !reflect.DeepEqual(cfg, Default()) {
		t.Fatalf("got %+v, %v", cfg, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "config.toml")
	cfg := Default()
	cfg.SaveDir = "~/Shots"
	cfg.Format = "jpeg"
	cfg.PopupTimeout = Duration{3 * time.Second}
	cfg.AfterCapture.Copy = false
	cfg.Hotkeys.CaptureScreen = ""
	cfg.Hotkeys.OCR = "Alt+Print"
	cfg.OCR.Languages = []string{"eng", "deu"}
	cfg.AfterCapture.Beautify = true
	cfg.Recording.SystemAudio, cfg.Recording.Microphone = true, true
	cfg.History.Limit = 5
	cfg.Hotkeys.History = ""
	cfg.Beautify = Beautify{Background: "solid:#112233", Padding: 10, CornerRadius: 4, Shadow: false, Aspect: "16:9"}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, cfg) {
		t.Fatalf("round trip:\n got %+v\nwant %+v", got, cfg)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `popup_timeout = "3s"`) {
		t.Fatalf("durations should be written as text:\n%s", data)
	}
}

func TestPartialFileKeepsDefaults(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("format = \"jpeg\"\n[hotkeys]\ncapture_area = \"ctrl+shift+4\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Format != "jpeg" || cfg.Hotkeys.CaptureArea != "ctrl+shift+4" ||
		cfg.Hotkeys.CaptureScreen != Default().Hotkeys.CaptureScreen || cfg.PopupTimeout != Default().PopupTimeout {
		t.Fatalf("cfg = %+v", cfg)
	}
}

func TestLoadRejectsUnknownKeysAndBadValues(t *testing.T) {
	cases := map[string]string{
		"unknown key":      "colour = \"red\"\n",
		"bad format":       "format = \"gif\"\n",
		"bad duration":     "popup_timeout = \"soon\"\n",
		"too long":         "popup_timeout = \"1h\"\n",
		"bad hotkey":       "[hotkeys]\ncapture_area = \"Hyper+A\"\n",
		"dup hotkey":       "[hotkeys]\ncapture_area = \"Print\"\ncapture_screen = \"print\"\n",
		"relative dir":     "save_dir = \"shots\"\n",
		"discards all":     "[after_capture]\nsave = false\ncopy = false\nshow_popup = false\n",
		"bad backend":      "backend = \"magic\"\n",
		"bad rec format":   "[recording]\nformat = \"avi\"\n",
		"history too long": "[history]\nlimit = 101\n",
		"history negative": "[history]\nlimit = -1\n",
		"dup history key":  "[hotkeys]\nhistory = \"Print\"\n",
		"bad fps":          "[recording]\nfps = 0\n",
		"long countdown":   "[recording]\ncountdown = \"1m\"\n",
		"dup record key":   "[hotkeys]\nrecord_area = \"Print\"\n",
		"not toml text":    "format = \n",
		"no ocr langs":     "[ocr]\nlanguages = []\n",
		"bad ocr lang":     "[ocr]\nlanguages = [\"en g\"]\n",
		"dup ocr key":      "[hotkeys]\nocr = \"Print\"\n",
		"bad background":   "[beautify]\nbackground = \"plaid\"\n",
		"bad aspect":       "[beautify]\naspect = \"3:2\"\n",
		"neg padding":      "[beautify]\npadding = -4\n",
		"missing image":    "[beautify]\nbackground = \"image:/nonexistent/bg.png\"\n",
	}
	for name, content := range cases {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestSaveRejectsInvalid(t *testing.T) {
	cfg := Default()
	cfg.Format = "bmp"
	if err := Save(filepath.Join(t.TempDir(), "c.toml"), cfg); err == nil {
		t.Fatal("expected error")
	}
}

func TestResolvedSaveDir(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	cfg := Default()
	cfg.SaveDir = "~/Shots"
	if got, err := cfg.ResolvedSaveDir(); err != nil || got != filepath.Join(home, "Shots") {
		t.Fatalf("got %q, %v", got, err)
	}
	cfg.SaveDir = "/tmp/x"
	if got, _ := cfg.ResolvedSaveDir(); got != "/tmp/x" {
		t.Fatalf("absolute: %q", got)
	}
}

func TestBeautifyStyle(t *testing.T) {
	s, err := Default().Beautify.Style()
	if err != nil {
		t.Fatal(err)
	}
	if s.Padding != 64 || s.CornerRadius != 12 || s.Shadow.IsZero() || s.Background.String() != "gradient:#5b8def,#a855f7,135" {
		t.Errorf("default style: %+v", s)
	}
	if got := BeautifyFromStyle(s); got != Default().Beautify {
		t.Errorf("round trip: %+v", got)
	}
}

func TestBeautifyEnabledDefaultsOn(t *testing.T) {
	dir := t.TempDir()
	without := filepath.Join(dir, "without.toml")
	if err := os.WriteFile(without, []byte("[beautify]\npadding = 10\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(without)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Beautify.Enabled {
		t.Error("a [beautify] table without enabled turned Beautify off")
	}
	off := filepath.Join(dir, "off.toml")
	if err := os.WriteFile(off, []byte("[beautify]\nenabled = false\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if cfg, err = Load(off); err != nil {
		t.Fatal(err)
	}
	if cfg.Beautify.Enabled {
		t.Error("enabled = false was not loaded")
	}
}
