package main

import (
	"bytes"
	"errors"
	"flag"
	"strings"
	"testing"
)

func TestRunVersion(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"version"}, &out, &errOut); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != "goshot dev\n" {
		t.Fatalf("stdout = %q", got)
	}
}

func TestRunUnknownCommandPrintsUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if err := run([]string{"bogus"}, &out, &errOut); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(errOut.String(), "usage: goshot") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestRunCaptureScreenRejectsBadFlags(t *testing.T) {
	cases := [][]string{
		{"capture", "screen", "--backend", "nope"},
		{"capture", "screen", "--no-save"},
		{"capture", "screen", "extra"},
	}
	for _, args := range cases {
		var out, errOut bytes.Buffer
		if err := run(args, &out, &errOut); err == nil {
			t.Errorf("%v: expected error", args)
		}
	}
}
