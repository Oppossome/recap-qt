package clipboard

import "testing"

func TestSelectTool(t *testing.T) {
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"XDG_SESSION_TYPE": "wayland"}, "wl-copy"},
		{map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, "wl-copy"},
		{map[string]string{"XDG_SESSION_TYPE": "x11"}, "xclip"},
		{map[string]string{"DISPLAY": ":0"}, "xclip"},
	}
	for _, c := range cases {
		got, err := selectTool(func(k string) string { return c.env[k] })
		if err != nil || got.name != c.want {
			t.Errorf("env %v: got %q, %v; want %q", c.env, got.name, err, c.want)
		}
	}
	if _, err := selectTool(func(string) string { return "" }); err == nil {
		t.Error("headless: expected error")
	}
}

func TestTextMIME(t *testing.T) {
	if got := textMIME(wlCopy); got != "text/plain;charset=utf-8" {
		t.Errorf("wl-copy: %q", got)
	}
	if got := textMIME(xclip); got != "UTF8_STRING" {
		t.Errorf("xclip: %q", got)
	}
}
