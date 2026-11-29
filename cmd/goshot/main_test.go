package main

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"image"
	stdpng "image/png"
	"os"
	"path/filepath"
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

func TestOCRAndPinCommands(t *testing.T) {
	var out, errOut bytes.Buffer
	if cmd, err := parse([]string{"ocr", "--local", "--backend", "x11"}, &out, &errOut); err != nil || !cmd.gui {
		t.Fatalf("ocr: %v gui=%v", err, cmd.gui)
	}
	dir := t.TempDir()
	png := filepath.Join(dir, "shot.png")
	f, err := os.Create(png)
	if err != nil {
		t.Fatal(err)
	}
	if err := stdpng.Encode(f, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if cmd, err := parse([]string{"pin", png}, &out, &errOut); err != nil || !cmd.gui {
		t.Fatalf("pin: %v gui=%v", err, cmd.gui)
	}
	notImage := filepath.Join(dir, "notes.txt")
	_ = os.WriteFile(notImage, []byte("hi"), 0o644)
	for _, args := range [][]string{
		{"ocr", "extra"},
		{"pin"},
		{"pin", "a.png", "b.png"},
		{"pin", filepath.Join(dir, "missing.png")},
		{"pin", notImage},
	} {
		if _, err := parse(args, &out, &errOut); err == nil {
			t.Errorf("%v: expected error", args)
		}
	}
}
