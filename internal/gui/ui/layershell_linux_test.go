package ui

import (
	"debug/elf"
	"os"
	"strings"
	"testing"
)

// TestLayerShellLinkedBeforeWayland guards the link order gtk4-layer-shell
// needs: when libwayland-client is loaded first, the compositor's
// layer-shell support goes undetected and every layer surface becomes a
// plain window.
func TestLayerShellLinkedBeforeWayland(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	f, err := elf.Open(exe)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}()
	libs, err := f.ImportedLibraries()
	if err != nil {
		t.Fatal(err)
	}
	layer, wayland := -1, -1
	for i, lib := range libs {
		switch {
		case strings.HasPrefix(lib, "libgtk4-layer-shell."):
			layer = i
		case strings.HasPrefix(lib, "libwayland-client."):
			wayland = i
		}
	}
	if layer < 0 {
		t.Fatalf("libgtk4-layer-shell is not linked directly: %v", libs)
	}
	if wayland >= 0 && wayland < layer {
		t.Errorf("libwayland-client (#%d) is linked before libgtk4-layer-shell (#%d): %v", wayland, layer, libs)
	}
}
