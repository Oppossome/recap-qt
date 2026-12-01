package autostart

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestCheckBackgroundResult(t *testing.T) {
	cases := []struct {
		name    string
		res     map[string]dbus.Variant
		want    bool
		wantErr bool
	}{
		{"granted", map[string]dbus.Variant{"autostart": dbus.MakeVariant(true)}, true, false},
		{"disabled", map[string]dbus.Variant{"autostart": dbus.MakeVariant(false)}, false, false},
		{"denied", map[string]dbus.Variant{"autostart": dbus.MakeVariant(false)}, true, true},
		{"missing", map[string]dbus.Variant{}, true, true},
		{"wrong type", map[string]dbus.Variant{"autostart": dbus.MakeVariant("yes")}, true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := checkBackgroundResult(c.res, c.want); (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
		})
	}
}

func TestFlatpakMarker(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if on, err := flatpakEnabled(); err != nil || on {
		t.Fatalf("initially: %v %v", on, err)
	}
	path, err := flatpakMarkerPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if on, err := flatpakEnabled(); err != nil || !on {
		t.Fatalf("with marker: %v %v", on, err)
	}
}
