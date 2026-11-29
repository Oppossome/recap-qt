package placement

import "testing"

func TestDetectPlacement(t *testing.T) {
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
