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
	if got := out.String(); got != "recap-qt dev\n" {
		t.Fatalf("stdout = %q", got)
	}
}

func TestUnknownCommandPrintsUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if _, err := parse([]string{"bogus"}, &out, &errOut); !errors.Is(err, flag.ErrHelp) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(errOut.String(), "usage: recap-qt") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestCaptureAreaIsGUI(t *testing.T) {
	var out, errOut bytes.Buffer
	cmd, err := parse([]string{"capture", "area", "--no-save", "--local", "--backend", "x11"}, &out, &errOut)
	if err != nil || !cmd.gui {
		t.Fatalf("parse: %v gui=%v", err, cmd.gui)
	}
}

func TestRejectsBadFlags(t *testing.T) {
	cases := [][]string{
		{"capture", "screen", "--backend", "nope"},
		{"capture", "screen", "--no-save"},
		{"capture", "screen", "extra"},
		{"capture", "area", "-popup-timeout", "3s"}, // moved to the config file
		{"daemon", "extra"},
		{"quit", "now"},
		{"settings", "x"},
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

func TestDaemonIsDefaultCommand(t *testing.T) {
	for _, args := range [][]string{{}, {"daemon"}, {"-config", "/tmp/x.toml", "daemon"}} {
		var out, errOut bytes.Buffer
		cmd, err := parse(args, &out, &errOut)
		if err != nil || !cmd.gui {
			t.Errorf("%v: err=%v gui=%v", args, err, cmd.gui)
		}
	}
}

func TestQuitWithoutDaemon(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	var out, errOut bytes.Buffer
	cmd, err := parse([]string{"quit"}, &out, &errOut)
	if err != nil || cmd.gui {
		t.Fatalf("parse: %v gui=%v", err, cmd.gui)
	}
	if err := cmd.run(context.Background()); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("err = %v", err)
	}
}

func TestRecordCommands(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, args := range [][]string{{"record", "area"}, {"record", "screen", "--no-save", "--local"}} {
		cmd, err := parse(args, &out, &errOut)
		if err != nil || !cmd.gui {
			t.Errorf("%v: err=%v gui=%v", args, err, cmd.gui)
		}
	}
	for _, args := range [][]string{{"record"}, {"record", "video"}, {"record", "area", "extra"}} {
		if _, err := parse(args, &out, &errOut); err == nil {
			t.Errorf("%v: expected error", args)
		}
	}
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	cmd, err := parse([]string{"record", "stop"}, &out, &errOut)
	if err != nil || cmd.gui {
		t.Fatalf("record stop: %v gui=%v", err, cmd.gui)
	}
	if err := cmd.run(context.Background()); err == nil || !strings.Contains(err.Error(), "not running") {
		t.Fatalf("record stop without daemon: %v", err)
	}
}

func TestOCRCommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if cmd, err := parse([]string{"ocr", "--local", "--backend", "x11"}, &out, &errOut); err != nil || !cmd.gui {
		t.Fatalf("ocr: %v gui=%v", err, cmd.gui)
	}
	for _, args := range [][]string{
		{"ocr", "extra"},
		{"pin", "shot.png"},
	} {
		if _, err := parse(args, &out, &errOut); err == nil {
			t.Errorf("%v: expected error", args)
		}
	}
}

func TestHistoryIsNotGUI(t *testing.T) {
	var out, errOut bytes.Buffer
	cmd, err := parse([]string{"history"}, &out, &errOut)
	if err != nil || cmd.gui || cmd.run == nil {
		t.Fatalf("parse: %v gui=%v", err, cmd.gui)
	}
}

func TestWantsConsole(t *testing.T) {
	cases := []struct {
		args []string
		want bool
	}{
		{nil, false},
		{[]string{"daemon"}, false},
		{[]string{"-v", "-config", "x.toml"}, false},
		{[]string{"-config", "daemon"}, false},
		{[]string{"-v", "-config", "x.toml", "daemon"}, false},
		{[]string{"capture", "screen"}, true},
		{[]string{"-config=x.toml", "version"}, true},
		{[]string{"-v", "doctor"}, true},
	}
	for _, c := range cases {
		if got := wantsConsole(c.args); got != c.want {
			t.Errorf("wantsConsole(%q) = %v, want %v", c.args, got, c.want)
		}
	}
}

func TestDoctorIsCLI(t *testing.T) {
	var out, errOut bytes.Buffer
	cmd, err := parse([]string{"doctor"}, &out, &errOut)
	if err != nil || cmd.gui || cmd.run == nil {
		t.Fatalf("parse: %v gui=%v", err, cmd.gui)
	}
}
