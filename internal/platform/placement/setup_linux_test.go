package placement

import "testing"

// withFlatpak makes inFlatpak report sandboxed for the rest of the test.
func withFlatpak(t *testing.T, sandboxed bool) {
	t.Helper()
	old := inFlatpak
	inFlatpak = func() bool { return sandboxed }
	t.Cleanup(func() { inFlatpak = old })
}

func TestDetectPlacement(t *testing.T) {
	withFlatpak(t, false)
	cases := []struct {
		env  map[string]string
		want placementMode
	}{
		{map[string]string{"XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "KDE"}, placementKWinScript},
		{map[string]string{"XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "GNOME"}, placementCompositor},
		{map[string]string{"WAYLAND_DISPLAY": "wayland-0", "XDG_CURRENT_DESKTOP": "Hyprland"}, placementCompositor},
		{map[string]string{"XDG_SESSION_TYPE": "x11", "XDG_CURRENT_DESKTOP": "KDE"}, placementNative},
	}
	for _, c := range cases {
		if got := detectPlacement(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%v: got %v, want %v", c.env, got, c.want)
		}
	}
}

func TestDetectPlacementFlatpakOnKDE(t *testing.T) {
	withFlatpak(t, true)
	env := map[string]string{"XDG_SESSION_TYPE": "wayland", "XDG_CURRENT_DESKTOP": "KDE"}
	if got := detectPlacement(func(k string) string { return env[k] }); got != placementCompositor {
		t.Fatalf("got %v, want placementCompositor", got)
	}
}
