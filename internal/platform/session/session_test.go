package session

import "testing"

func TestDetect(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want Kind
	}{
		{"wayland", map[string]string{"XDG_SESSION_TYPE": "wayland"}, Wayland},
		{"wayland uppercase", map[string]string{"XDG_SESSION_TYPE": "Wayland"}, Wayland},
		{"wayland without session type", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, Wayland},
		{"x11", map[string]string{"XDG_SESSION_TYPE": "x11"}, X11},
		{"x11 session wins over WAYLAND_DISPLAY", map[string]string{"XDG_SESSION_TYPE": "x11", "WAYLAND_DISPLAY": "wayland-0"}, X11},
		{"bare DISPLAY", map[string]string{"DISPLAY": ":1"}, X11},
		{"tty session with DISPLAY", map[string]string{"XDG_SESSION_TYPE": "tty", "DISPLAY": ":0"}, X11},
		{"headless", map[string]string{}, Unknown},
	}
	for _, c := range cases {
		if got := Detect(func(k string) string { return c.env[k] }); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestIsKDE(t *testing.T) {
	cases := map[string]bool{"KDE": true, "kde": true, "ubuntu:GNOME": false, "": false}
	for desktop, want := range cases {
		env := func(k string) string {
			if k == "XDG_CURRENT_DESKTOP" {
				return desktop
			}
			return ""
		}
		if got := IsKDE(env); got != want {
			t.Errorf("%q: got %v, want %v", desktop, got, want)
		}
	}
}
