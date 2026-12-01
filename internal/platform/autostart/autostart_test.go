package autostart

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLauncher(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved
	}
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"appimage wins", map[string]string{"APPIMAGE": "/home/u/recap-qt.AppImage", "RECAP_QT_EXEC": "recap-qt"}, "/home/u/recap-qt.AppImage"},
		{"packager override", map[string]string{"RECAP_QT_EXEC": "recap-qt"}, "recap-qt"},
		{"running binary", map[string]string{}, self},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, err := launcher(func(k string) string { return c.env[k] })
			if err != nil || got != c.want {
				t.Fatalf("launcher() = %q, %v; want %q", got, err, c.want)
			}
		})
	}
}
