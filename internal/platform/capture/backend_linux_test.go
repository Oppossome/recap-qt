package capture

import (
	"errors"
	"slices"
	"testing"
)

// withFlatpak makes inFlatpak report sandboxed for the rest of the test.
func withFlatpak(t *testing.T, sandboxed bool) {
	t.Helper()
	old := inFlatpak
	inFlatpak = func() bool { return sandboxed }
	t.Cleanup(func() { inFlatpak = old })
}

func TestAutoBackends(t *testing.T) {
	withFlatpak(t, false)
	cases := []struct {
		name string
		env  map[string]string
		want []Backend
	}{
		{"kde wayland", map[string]string{"XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "KDE"}, []Backend{BackendKWin, BackendPortal}},
		{"gnome wayland", map[string]string{"XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "ubuntu:GNOME"}, []Backend{BackendPortal}},
		{"wayland without session type", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, []Backend{BackendPortal}},
		{"x11", map[string]string{"XDG_SESSION_TYPE": "x11", "XDG_CURRENT_DESKTOP": "KDE"}, []Backend{BackendX11}},
		{"bare DISPLAY", map[string]string{"DISPLAY": ":1"}, []Backend{BackendX11}},
		{"headless", map[string]string{}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := autoBackends(func(k string) string { return c.env[k] })
			if !slices.Equal(got, c.want) {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestFlatpakUsesPortalOnKDE(t *testing.T) {
	withFlatpak(t, true)
	env := map[string]string{"XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "KDE"}
	got := autoBackends(func(k string) string { return env[k] })
	if want := []Backend{BackendPortal}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestFlatpakRejectsExplicitKWin(t *testing.T) {
	withFlatpak(t, true)
	if _, err := open(BackendKWin); !errors.Is(err, errKWinInFlatpak) {
		t.Fatalf("open(kwin) err = %v, want errKWinInFlatpak", err)
	}
}
