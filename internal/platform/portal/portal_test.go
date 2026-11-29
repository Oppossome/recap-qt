//go:build linux

package portal

import (
	"errors"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestParseResponse(t *testing.T) {
	results := map[string]dbus.Variant{"uri": dbus.MakeVariant("file:///tmp/x.png")}

	got, err := parseResponse("M", []any{uint32(0), results})
	if err != nil || got["uri"].Value() != "file:///tmp/x.png" {
		t.Fatalf("success: got %v, %v", got, err)
	}

	if _, err := parseResponse("M", []any{uint32(1), results}); !errors.Is(err, ErrCancelled) {
		t.Fatalf("cancelled: got %v", err)
	}
	if _, err := parseResponse("M", []any{uint32(2), results}); err == nil || errors.Is(err, ErrCancelled) {
		t.Fatalf("other failure: got %v", err)
	}
	if _, err := parseResponse("M", []any{uint32(0)}); err == nil {
		t.Fatal("short body: expected error")
	}
	if _, err := parseResponse("M", []any{"0", results}); err == nil {
		t.Fatal("bad code type: expected error")
	}
}
