// Command recap-qt is a screenshot and screen recording tool.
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
	"strings"

	"github.com/Oppossome/recap-qt/internal/app"
	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	"github.com/Oppossome/recap-qt/internal/ipc"
	"github.com/Oppossome/recap-qt/internal/platform/capture"
	"github.com/Oppossome/recap-qt/internal/platform/console"
)

var version = "dev"

const usage = `usage: recap-qt [-v] [-config file] [command] [flags]

commands:
  daemon           run in the background with the tray icon and hotkeys
                   (the default when no command is given)
  capture area     select an area or window, annotate it, Enter to commit
  capture screen   capture all screens to a file and/or the clipboard
  record area      select an area and record it (the recording bar has Stop)
  record screen    record all screens
  record stop      stop the daemon's current recording and save it
  ocr              select an area and copy its text (needs tesseract)
  history          open or close the History overlay of recent captures
  settings         open the settings window
  quit             stop the running daemon
  doctor           check the session, backends and runtime tools
  version          print the version

capture area and ocr use the running daemon when there is one.
`

// command is a parsed invocation ready to run.
type command struct {
	run func(ctx context.Context) error
	// gui commands open windows and must run under Qt's event loop (ui.Run).
	gui bool
}

func main() {
	if wantsConsole(os.Args[1:]) {
		if err := console.AttachParent(); err != nil {
			fmt.Fprintln(os.Stderr, "recap-qt:", err)
		}
	}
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

// wantsConsole reports whether args name a CLI command that prints to the
// terminal, as opposed to the daemon, which must not hold the terminal's
// console on Windows (closing the terminal would kill it).
func wantsConsole(args []string) bool {
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "-config" || a == "--config":
			i++ // skip the value
		case strings.HasPrefix(a, "-"):
		default:
			return a != "daemon"
		}
	}
	return false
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
		fmt.Fprintln(os.Stderr, "recap-qt:", err)
		return 1
	}
}

func parse(args []string, stdout, stderr io.Writer) (command, error) {
	global := flag.NewFlagSet("recap-qt", flag.ContinueOnError)
	global.SetOutput(stderr)
	global.Usage = func() { _, _ = fmt.Fprint(stderr, usage) }
	verbose := global.Bool("v", false, "verbose logging")
	cfgFlag := global.String("config", "", "config file (default: <user config dir>/recap-qt/config.toml)")
	if err := global.Parse(args); err != nil {
		return command{}, err
	}
	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level})))
	cfgPath := func() (string, error) {
		if *cfgFlag != "" {
			return *cfgFlag, nil
		}
		return config.DefaultPath()
	}

	rest := global.Args()
	switch {
	case len(rest) == 0 || (len(rest) == 1 && rest[0] == "daemon"):
		return command{gui: true, run: func(ctx context.Context) error {
			path, err := cfgPath()
			if err != nil {
				return err
			}
			return app.RunDaemon(ctx, path)
		}}, nil
	case len(rest) >= 2 && rest[0] == "capture" && rest[1] == "screen":
		return parseCaptureScreen(rest[2:], stdout, stderr, cfgPath)
	case len(rest) >= 2 && rest[0] == "capture" && rest[1] == "area":
		return parseCaptureArea(rest[2:], stdout, stderr, cfgPath)
	case len(rest) == 1 && rest[0] == "settings":
		return command{gui: true, run: func(ctx context.Context) error {
			if ok, err := app.OpenSettingsViaDaemon(ctx); ok {
				return err
			}
			path, err := cfgPath()
			if err != nil {
				return err
			}
			cfg, err := config.Load(path)
			if err != nil {
				return err
			}
			return app.ShowSettings(ctx, path, cfg, nil, nil)
		}}, nil
	case len(rest) == 2 && rest[0] == "record" && rest[1] == "stop":
		return command{run: func(ctx context.Context) error {
			_, ok, err := app.ForwardCapture(ctx, ipc.CmdRecordStop, false, "")
			if !ok {
				return errors.New("recap-qt is not running (a recording started with --local stops from its recording bar)")
			}
			return err
		}}, nil
	case len(rest) >= 2 && rest[0] == "record" && (rest[1] == "area" || rest[1] == "screen"):
		return parseRecord(rest[1:], stdout, stderr, cfgPath)
	case len(rest) >= 1 && rest[0] == "ocr":
		return parseOCR(rest[1:], stdout, stderr, cfgPath)
	case len(rest) == 1 && rest[0] == "history":
		return command{run: app.ToggleHistoryViaDaemon}, nil
	case len(rest) == 1 && rest[0] == "quit":
		return command{run: app.QuitDaemon}, nil
	case len(rest) == 1 && rest[0] == "doctor":
		return command{run: func(ctx context.Context) error {
			cfg, err := loadConfig(cfgPath, "")
			if err != nil {
				return err
			}
			return app.Doctor(ctx, cfg, stdout)
		}}, nil
	case len(rest) == 1 && rest[0] == "version":
		return command{run: func(context.Context) error {
			_, err := fmt.Fprintln(stdout, "recap-qt", version)
			return err
		}}, nil
	default:
		global.Usage()
		return command{}, flag.ErrHelp
	}
}

// loadConfig reads the config and applies a --backend override.
func loadConfig(cfgPath func() (string, error), backend capture.Backend) (config.Config, error) {
	path, err := cfgPath()
	if err != nil {
		return config.Config{}, err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return config.Config{}, err
	}
	if backend != "" {
		cfg.Backend = backend
	}
	return cfg, nil
}

func backendFlag(fs *flag.FlagSet) *string {
	return fs.String("backend", "", "capture backend: auto, kwin, portal, x11, gdi (default: from config)")
}

// parseFlags parses fs and validates the optional --backend override.
func parseFlags(fs *flag.FlagSet, args []string, backendName *string) (capture.Backend, error) {
	if err := fs.Parse(args); err != nil {
		return "", err
	}
	if fs.NArg() > 0 {
		return "", fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	if *backendName == "" {
		return "", nil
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

func parseCaptureScreen(args []string, stdout, stderr io.Writer, cfgPath func() (string, error)) (command, error) {
	fs := flag.NewFlagSet("capture screen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("o", "", "output file (.png or .jpg); default: the configured screenshot folder")
	copyFlag := fs.Bool("c", false, "also copy the image to the clipboard")
	noSave := fs.Bool("no-save", false, "do not write a file (requires -c)")
	backendName := backendFlag(fs)
	backend, err := parseFlags(fs, args, backendName)
	if err != nil {
		return command{}, err
	}
	opts := app.CaptureScreenOptions{OutputPath: *outPath, NoSave: *noSave, Clipboard: *copyFlag}
	if err := opts.Validate(); err != nil {
		return command{}, err
	}
	return command{run: func(ctx context.Context) error {
		cfg, err := loadConfig(cfgPath, backend)
		if err != nil {
			return err
		}
		opts.Config = cfg
		res, err := app.CaptureScreen(ctx, opts)
		if err != nil {
			return err
		}
		return printPath(stdout, res.Path)
	}}, nil
}

func parseCaptureArea(args []string, stdout, stderr io.Writer, cfgPath func() (string, error)) (command, error) {
	fs := flag.NewFlagSet("capture area", flag.ContinueOnError)
	fs.SetOutput(stderr)
	noSave := fs.Bool("no-save", false, "do not save when committing with Enter (Save is still in the popup)")
	local := fs.Bool("local", false, "capture in this process even if the daemon is running")
	backendName := backendFlag(fs)
	backend, err := parseFlags(fs, args, backendName)
	if err != nil {
		return command{}, err
	}
	return forwardOrRunLocally(ipc.CmdCaptureArea, *noSave, *local, backend, stdout, cfgPath,
		func(ctx context.Context, cfg config.Config) (string, error) {
			res, err := app.CaptureArea(ctx, app.CaptureAreaOptions{Config: cfg, NoSave: *noSave})
			return res.Path, err
		}), nil
}

func parseRecord(args []string, stdout, stderr io.Writer, cfgPath func() (string, error)) (command, error) {
	fullScreen := args[0] == "screen"
	fs := flag.NewFlagSet("record "+args[0], flag.ContinueOnError)
	fs.SetOutput(stderr)
	noSave := fs.Bool("no-save", false, "do not save the recording (the popup still offers Save)")
	local := fs.Bool("local", false, "record in this process even if the daemon is running")
	backendName := backendFlag(fs)
	backend, err := parseFlags(fs, args[1:], backendName)
	if err != nil {
		return command{}, err
	}
	cmd := ipc.CmdRecordArea
	if fullScreen {
		cmd = ipc.CmdRecordScreen
	}
	return forwardOrRunLocally(cmd, *noSave, *local, backend, stdout, cfgPath,
		func(ctx context.Context, cfg config.Config) (string, error) {
			return app.Record(ctx, app.RecordOptions{Config: cfg, FullScreen: fullScreen, NoSave: *noSave})
		}), nil
}

// forwardOrRunLocally builds a GUI command that hands cmd to the running
// daemon, or (with --local, or when no daemon runs) calls runLocal with the
// loaded config. Either way it prints the saved path, if any.
func forwardOrRunLocally(cmd ipc.Command, noSave, local bool, backend capture.Backend, stdout io.Writer,
	cfgPath func() (string, error), runLocal func(context.Context, config.Config) (string, error),
) command {
	return command{gui: true, run: func(ctx context.Context) error {
		if !local {
			path, ok, err := app.ForwardCapture(ctx, cmd, noSave, string(backend))
			if ok {
				if err != nil {
					return err
				}
				return printPath(stdout, path)
			}
			slog.Debug("no daemon running; running in this process", "command", cmd)
		}
		cfg, err := loadConfig(cfgPath, backend)
		if err != nil {
			return err
		}
		path, err := runLocal(ctx, cfg)
		if err != nil {
			return err
		}
		return printPath(stdout, path)
	}}
}

func parseOCR(args []string, stdout, stderr io.Writer, cfgPath func() (string, error)) (command, error) {
	fs := flag.NewFlagSet("ocr", flag.ContinueOnError)
	fs.SetOutput(stderr)
	local := fs.Bool("local", false, "capture in this process even if the daemon is running")
	backendName := backendFlag(fs)
	backend, err := parseFlags(fs, args, backendName)
	if err != nil {
		return command{}, err
	}
	return command{gui: true, run: func(ctx context.Context) error {
		if !*local {
			text, ok, err := app.ForwardOCR(ctx, string(backend))
			if ok {
				if err != nil {
					return err
				}
				return printText(stdout, text)
			}
			slog.Debug("no daemon running; running in this process", "command", ipc.CmdOCR)
		}
		cfg, err := loadConfig(cfgPath, backend)
		if err != nil {
			return err
		}
		text, err := app.OCR(ctx, app.OCROptions{Config: cfg})
		if err != nil {
			return err
		}
		return printText(stdout, text)
	}}, nil
}

func printText(w io.Writer, text string) error {
	if _, err := fmt.Fprintln(w, text); err != nil {
		return fmt.Errorf("print text: %w", err)
	}
	return nil
}
