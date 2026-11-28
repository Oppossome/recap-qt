// Command goshot is a screenshot and screen recording tool.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"

	"github.com/Oppossome/goshot/internal/app"
	"github.com/Oppossome/goshot/internal/capture"
)

var version = "dev"

const usage = `usage: goshot [-v] <command> [flags]

commands:
  capture screen   capture all screens to a file and/or the clipboard
  version          print the version
`

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "goshot:", err)
		}
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	global := flag.NewFlagSet("goshot", flag.ContinueOnError)
	global.SetOutput(stderr)
	global.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	verbose := global.Bool("v", false, "verbose logging")
	if err := global.Parse(args); err != nil {
		return err
	}
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	rest := global.Args()
	switch {
	case len(rest) >= 2 && rest[0] == "capture" && rest[1] == "screen":
		return runCaptureScreen(ctx, rest[2:], stdout, stderr)
	case len(rest) == 1 && rest[0] == "version":
		_, err := fmt.Fprintln(stdout, "goshot", version)
		return err
	default:
		global.Usage()
		return flag.ErrHelp
	}
}

func runCaptureScreen(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("capture screen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("o", "", "output file (.png or .jpg); default: ~/Pictures/Screenshots/goshot_<time>.png")
	copyFlag := fs.Bool("c", false, "also copy the image to the clipboard")
	noSave := fs.Bool("no-save", false, "do not write a file (requires -c)")
	backendName := fs.String("backend", string(capture.BackendAuto), "capture backend: auto, kwin, portal, x11, gdi")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	backend, err := capture.ParseBackend(*backendName)
	if err != nil {
		return err
	}

	res, err := app.CaptureScreen(ctx, app.CaptureScreenOptions{
		Backend:    backend,
		OutputPath: *outPath,
		NoSave:     *noSave,
		Clipboard:  *copyFlag,
	})
	if err != nil {
		return err
	}
	if res.Path != "" {
		if _, err := fmt.Fprintln(stdout, res.Path); err != nil {
			return fmt.Errorf("print output path: %w", err)
		}
	}
	return nil
}
