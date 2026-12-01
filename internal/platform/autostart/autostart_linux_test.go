package autostart

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnableDisable(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	if on, err := Enabled(); err != nil || on {
		t.Fatalf("initially: %v %v", on, err)
	}
	if err := Set(true); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(cfgHome, "autostart", "recap-qt.desktop"))
	if err != nil || !strings.Contains(string(data), " daemon\n") || !strings.HasPrefix(string(data), "[Desktop Entry]\n") {
		t.Fatalf("entry = %q, %v", data, err)
	}
	if on, err := Enabled(); err != nil || !on {
		t.Fatalf("after enable: %v %v", on, err)
	}
	if err := Set(false); err != nil {
		t.Fatal(err)
	}
	if on, _ := Enabled(); on {
		t.Fatal("still enabled after disable")
	}
	if err := Set(false); err != nil {
		t.Fatalf("disabling twice: %v", err)
	}
}

func TestHiddenEntryCountsAsDisabled(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	path := filepath.Join(cfgHome, "autostart", "recap-qt.desktop")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(desktopEntry("/usr/bin/recap-qt")+"Hidden=true\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if on, _ := Enabled(); on {
		t.Fatal("Hidden=true entry should count as disabled")
	}
}

func TestExecQuoting(t *testing.T) {
	if got := desktopEntry("/opt/my apps/recap-qt"); !strings.Contains(got, `Exec="/opt/my apps/recap-qt" daemon`) {
		t.Fatalf("entry = %q", got)
	}
	if got := desktopEntry("/usr/bin/recap-qt"); !strings.Contains(got, "Exec=/usr/bin/recap-qt daemon") {
		t.Fatalf("entry = %q", got)
	}
}
