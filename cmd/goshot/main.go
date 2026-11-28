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
	"time"

	"github.com/Oppossome/goshot/internal/app"
	"github.com/Oppossome/goshot/internal/capture"
	"github.com/Oppossome/goshot/internal/ui"
)

var version = "dev"

const usage = `usage: goshot [-v] <command> [flags]

commands:
  capture area     select an area or window, then show the Quick Access popup
  capture screen   capture all screens to a file and/or the clipboard
  version          print the version
`

// command is a parsed invocation ready to run.
type command struct {
	run func(ctx context.Context) error
	// gui commands open windows and must run under Gio's main loop.
	gui bool
}

func main() {
	cmd, err := parse(os.Args[1:], os.Stdout, os.Stderr)
	if err != nil {
		os.Exit(exitCode(err))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if cmd.gui {
		ui.Run(func() error { return cmd.run(ctx) }, exitCode)
	}
	os.Exit(exitCode(cmd.run(ctx)))
}

// exitCode reports err to the user and maps it to a process exit status.
func exitCode(err error) int {
	switch {
	case err == nil:
		return 0
	case errors.Is(err, flag.ErrHelp):
		return 2
	case errors.Is(err, context.Canceled):
		return 130 // interrupted (Ctrl-C)
	case errors.Is(err, app.ErrCancelled):
		return 1
	default:
		fmt.Fprintln(os.Stderr, "goshot:", err)
		return 1
	}
}

func parse(args []string, stdout, stderr io.Writer) (command, error) {
	global := flag.NewFlagSet("goshot", flag.ContinueOnError)
	global.SetOutput(stderr)
	global.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	verbose := global.Bool("v", false, "verbose logging")
	if err := global.Parse(args); err != nil {
		return command{}, err
	}
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})))

	rest := global.Args()
	switch {
	case len(rest) >= 2 && rest[0] == "capture" && rest[1] == "screen":
		return parseCaptureScreen(rest[2:], stdout, stderr)
	case len(rest) >= 2 && rest[0] == "capture" && rest[1] == "area":
		return parseCaptureArea(rest[2:], stdout, stderr)
	case len(rest) == 1 && rest[0] == "version":
		return command{run: func(context.Context) error {
			_, err := fmt.Fprintln(stdout, "goshot", version)
			return err
		}}, nil
	default:
		global.Usage()
		return command{}, flag.ErrHelp
	}
}

func backendFlag(fs *flag.FlagSet) *string {
	return fs.String("backend", string(capture.BackendAuto), "capture backend: auto, kwin, portal, x11, gdi")
}

func parseFlags(fs *flag.FlagSet, args []string, backendName *string) (capture.Backend, error) {
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if fs.NArg() > 0 {
		return "", fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	return capture.ParseBackend(*backendName)
}

func printPath(w io.Writer, path string) error {
	if path == "" {
		return nil
	}
	if _, err := fmt.Fprintln(w, path); err != nil {
		return fmt.Errorf("print output path: %w", err)
	}
	return nil
}

func parseCaptureScreen(args []string, stdout, stderr io.Writer) (command, error) {
	fs := flag.NewFlagSet("capture screen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("o", "", "output file (.png or .jpg); default: ~/Pictures/Screenshots/goshot_<time>.png")
	copyFlag := fs.Bool("c", false, "also copy the image to the clipboard")
	noSave := fs.Bool("no-save", false, "do not write a file (requires -c)")
	backendName := backendFlag(fs)
	backend, err := parseFlags(fs, args, backendName)
	if err != nil {
		return command{}, err
	}
	opts := app.CaptureScreenOptions{Backend: backend, OutputPath: *outPath, NoSave: *noSave, Clipboard: *copyFlag}
	if err := opts.Validate(); err != nil {
		return command{}, err
	}
	return command{run: func(ctx context.Context) error {
		res, err := app.CaptureScreen(ctx, opts)
		if err != nil {
			return err
		}
		return printPath(stdout, res.Path)
	}}, nil
}

func parseCaptureArea(args []string, stdout, stderr io.Writer) (command, error) {
	fs := flag.NewFlagSet("capture area", flag.ContinueOnError)
	fs.SetOutput(stderr)
	copyFlag := fs.Bool("c", false, "copy the selection to the clipboard immediately")
	noSave := fs.Bool("no-save", false, "do not save automatically (use Save in the popup)")
	timeout := fs.Duration("popup-timeout", 10*time.Second, "how long the Quick Access popup stays open")
	backendName := backendFlag(fs)
	backend, err := parseFlags(fs, args, backendName)
	if err != nil {
		return command{}, err
	}
	if *timeout <= 0 {
		return command{}, errors.New("-popup-timeout must be positive")
	}
	opts := app.CaptureAreaOptions{Backend: backend, NoSave: *noSave, Clipboard: *copyFlag, PopupTimeout: *timeout}
	return command{gui: true, run: func(ctx context.Context) error {
		res, err := app.CaptureArea(ctx, opts)
		if err != nil {
			return err
		}
		return printPath(stdout, res.Path)
	}}, nil
}
