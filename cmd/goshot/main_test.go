package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"strings"
	"testing"
)

func TestVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	cmd, err := parse([]string{"version"}, &out, &errOut)
	if err != nil || cmd.gui {
		t.Fatalf("parse: %v gui=%v", err, cmd.gui)
	}
	if err := cmd.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "goshot dev\n" {
		t.Fatalf("stdout = %q", got)
	}
}

func TestUnknownCommandPrintsUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if _, err := parse([]string{"bogus"}, &out, &errOut); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(errOut.String(), "usage: goshot") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestCaptureAreaIsGUI(t *testing.T) {
	var out, errOut bytes.Buffer
	cmd, err := parse([]string{"capture", "area", "--no-save", "-popup-timeout", "3s"}, &out, &errOut)
	if err != nil || !cmd.gui {
		t.Fatalf("parse: %v gui=%v", err, cmd.gui)
	}
}

func TestRejectsBadFlags(t *testing.T) {
	cases := [][]string{
		{"capture", "screen", "--backend", "nope"},
		{"capture", "screen", "--no-save"},
		{"capture", "screen", "extra"},
		{"capture", "area", "-popup-timeout", "0s"},
		{"capture", "area", "--backend", "nope"},
		{"capture", "area", "-c"}, // Enter always copies now
		{"edit", "in.png"},        // the separate editor was removed
	}
	for _, args := range cases {
		var out, errOut bytes.Buffer
		if _, err := parse(args, &out, &errOut); err == nil {
			t.Errorf("%v: expected error", args)
		}
	}
}
