//go:build linux

package portal

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/godbus/dbus/v5"
)

// Diagnosis describes the health of the xdg-desktop-portal frontend.
type Diagnosis struct {
	// Interfaces are the org.freedesktop.portal.* interfaces the frontend
	// exports, sorted.
	Interfaces []string
	// Stale is true when the frontend was started without
	// XDG_CURRENT_DESKTOP. It then cannot pick the desktop's backend and
	// hides interfaces such as ScreenCast, Screenshot and GlobalShortcuts.
	Stale bool
}

// RestartHint is the command that fixes a stale portal frontend.
const RestartHint = "systemctl --user restart xdg-desktop-portal.service"

// Diagnose inspects the portal frontend on the session bus.
func Diagnose(ctx context.Context) (Diagnosis, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return Diagnosis{}, fmt.Errorf("connect to session bus: %w", err)
	}
	defer func() { _ = conn.Close() }()

	var introspection string
	if err := Object(conn).CallWithContext(ctx, "org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&introspection); err != nil {
		return Diagnosis{}, fmt.Errorf("introspect portal: %w", err)
	}
	ifaces, err := parseInterfaces(introspection)
	if err != nil {
		return Diagnosis{}, err
	}
	var pid uint32
	if err := conn.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetConnectionUnixProcessID", 0, busName).Store(&pid); err != nil {
		return Diagnosis{}, fmt.Errorf("find portal frontend process: %w", err)
	}
	environ, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", pid))
	if err != nil {
		return Diagnosis{}, fmt.Errorf("read portal frontend environment: %w", err)
	}
	return Diagnosis{Interfaces: ifaces, Stale: !hasEnv(environ, "XDG_CURRENT_DESKTOP")}, nil
}

// parseInterfaces extracts the portal interfaces from introspection XML.
func parseInterfaces(introspection string) ([]string, error) {
	var node struct {
		Interfaces []struct {
			Name string `xml:"name,attr"`
		} `xml:"interface"`
	}
	if err := xml.Unmarshal([]byte(introspection), &node); err != nil {
		return nil, fmt.Errorf("parse portal introspection: %w", err)
	}
	var names []string
	for _, i := range node.Interfaces {
		if strings.HasPrefix(i.Name, "org.freedesktop.portal.") {
			names = append(names, i.Name)
		}
	}
	slices.Sort(names)
	return names, nil
}

// hasEnv reports whether a NUL-separated environment block sets name to a
// non-empty value.
func hasEnv(environ []byte, name string) bool {
	prefix := []byte(name + "=")
	for kv := range bytes.SplitSeq(environ, []byte{0}) {
		if bytes.HasPrefix(kv, prefix) && len(kv) > len(prefix) {
			return true
		}
	}
	return false
}
