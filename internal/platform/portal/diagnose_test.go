//go:build linux

package portal

import (
	"slices"
	"testing"
)

func TestParseInterfaces(t *testing.T) {
	const xml = `<!DOCTYPE node PUBLIC "-//freedesktop//DTD D-BUS Object Introspection 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/introspect.dtd">
<node>
  <interface name="org.freedesktop.DBus.Properties"/>
  <interface name="org.freedesktop.portal.Screenshot"><method name="Screenshot"/></interface>
  <interface name="org.freedesktop.portal.Background"/>
  <node name="request"/>
</node>`
	got, err := parseInterfaces(xml)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"org.freedesktop.portal.Background", "org.freedesktop.portal.Screenshot"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestHasEnv(t *testing.T) {
	env := []byte("HOME=/home/u\x00XDG_CURRENT_DESKTOP=KDE\x00EMPTY=\x00")
	if !hasEnv(env, "XDG_CURRENT_DESKTOP") {
		t.Error("XDG_CURRENT_DESKTOP not found")
	}
	if hasEnv(env, "EMPTY") {
		t.Error("empty value counted as set")
	}
	if hasEnv(env, "XDG_CURRENT") {
		t.Error("prefix of a name counted as set")
	}
	if hasEnv([]byte("HOME=/home/u\x00"), "XDG_CURRENT_DESKTOP") {
		t.Error("missing variable counted as set")
	}
}
