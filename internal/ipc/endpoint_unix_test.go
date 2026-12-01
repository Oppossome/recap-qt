//go:build !windows

package ipc

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSocketPathFor(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want string
	}{
		{"runtime dir", map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000"}, "/run/user/1000/recap-qt.sock"},
		{
			"flatpak",
			map[string]string{"XDG_RUNTIME_DIR": "/run/user/1000", "FLATPAK_ID": "io.github.oppossome.recap_qt"},
			"/run/user/1000/app/io.github.oppossome.recap_qt/recap-qt.sock",
		},
		{"no runtime dir", map[string]string{}, filepath.Join(os.TempDir(), fmt.Sprintf("recap-qt-%d.sock", os.Getuid()))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := socketPathFor(func(k string) string { return c.env[k] }); got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
}
