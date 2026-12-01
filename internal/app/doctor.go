package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/platform/capture"
	"github.com/Oppossome/recap-qt/internal/platform/ocr"
)

// ErrDoctorFailed is returned by Doctor when a required check fails.
var ErrDoctorFailed = errors.New("some checks failed")

// Status is the outcome of one doctor check.
type Status int

// Check outcomes.
const (
	StatusOK   Status = iota
	StatusInfo        // informational, not pass/fail
	StatusWarn        // optional feature unavailable
	StatusFail        // required feature unavailable
)

func (s Status) String() string {
	switch s {
	case StatusOK:
		return "ok"
	case StatusInfo:
		return "--"
	case StatusWarn:
		return "warn"
	default:
		return "FAIL"
	}
}

// Check is one line of the doctor report.
type Check struct {
	Name   string
	Status Status
	Detail string
	// Hint suggests a fix; it is shown only when Status is warn or fail.
	Hint string
}

// Section groups related checks.
type Section struct {
	Title  string
	Checks []Check
}

// Report is the result of Doctor.
type Report []Section

// Failed reports whether any check failed.
func (r Report) Failed() bool {
	for _, s := range r {
		for _, c := range s.Checks {
			if c.Status == StatusFail {
				return true
			}
		}
	}
	return false
}

// Write prints the report as plain text, suitable for bug reports.
func (r Report) Write(w io.Writer) error {
	var b strings.Builder
	for i, s := range r {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(s.Title + "\n")
		for _, c := range s.Checks {
			fmt.Fprintf(&b, "  [%-4s] %s", c.Status, c.Name)
			if c.Detail != "" {
				b.WriteString(": " + c.Detail)
			}
			b.WriteByte('\n')
			if c.Hint != "" && (c.Status == StatusWarn || c.Status == StatusFail) {
				b.WriteString("         -> " + c.Hint + "\n")
			}
		}
	}
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

// probes are the environment queries Doctor makes, replaceable in tests.
type probes struct {
	env      func(string) string
	lookPath func(string) (string, error)
	// run executes a program and returns its combined output.
	run         func(ctx context.Context, name string, args ...string) ([]byte, error)
	ocrLangs    func(ctx context.Context) ([]string, error)
	autoChain   func() []capture.Backend
	openCapture func(capture.Backend) error
	platform    platformProbes
}

func systemProbes() probes {
	return probes{
		env:      os.Getenv,
		lookPath: exec.LookPath,
		run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			return exec.CommandContext(ctx, name, args...).CombinedOutput() //nolint:wrapcheck // callers add context
		},
		ocrLangs:  ocr.InstalledLanguages,
		autoChain: capture.AutoChain,
		openCapture: func(b capture.Backend) error {
			c, err := capture.New(b)
			if err != nil {
				return err //nolint:wrapcheck // shown as the check detail
			}
			return c.Close() //nolint:wrapcheck // shown as the check detail
		},
		platform: systemPlatformProbes(),
	}
}

// Doctor checks the session, backends and runtime tools recap-qt relies on,
// writes the report to w and returns ErrDoctorFailed if a required check
// failed.
func Doctor(ctx context.Context, cfg config.Config, w io.Writer) error {
	report := buildReport(ctx, cfg, systemProbes())
	if err := report.Write(w); err != nil {
		return err
	}
	if report.Failed() {
		return ErrDoctorFailed
	}
	return nil
}

func buildReport(ctx context.Context, cfg config.Config, p probes) Report {
	report := Report{
		{Title: "Session", Checks: sessionChecks(p)},
		{Title: "Capture", Checks: captureChecks(cfg, p)},
		{Title: "Recording", Checks: recordingChecks(ctx, p)},
		{Title: "Clipboard", Checks: clipboardChecks(p)},
		{Title: "OCR", Checks: ocrChecks(ctx, cfg, p)},
		{Title: "Hotkeys", Checks: hotkeyChecks(p)},
	}
	if portal := portalChecks(ctx, p); len(portal) > 0 {
		report = append(report, Section{Title: "Desktop portal", Checks: portal})
	}
	return report
}

func captureChecks(cfg config.Config, p probes) []Check {
	checks := []Check{{Name: "configured backend", Status: StatusInfo, Detail: string(cfg.Backend)}}
	chain := p.autoChain()
	if len(chain) == 0 {
		return append(checks, Check{Name: "auto backends", Status: StatusFail, Detail: "none fit this session"})
	}
	usable := 0
	for _, b := range chain {
		c := Check{Name: "backend " + string(b), Status: StatusOK, Detail: "available"}
		if err := p.openCapture(b); err != nil {
			c.Status, c.Detail = StatusWarn, err.Error()
		} else {
			usable++
		}
		checks = append(checks, c)
	}
	if usable == 0 {
		checks = append(checks, Check{Name: "auto backends", Status: StatusFail, Detail: "none of " + joinBackends(chain) + " is usable"})
	}
	return checks
}

func joinBackends(chain []capture.Backend) string {
	names := make([]string, len(chain))
	for i, b := range chain {
		names[i] = string(b)
	}
	return strings.Join(names, ", ")
}

// toolCheck reports whether a program is on PATH.
func toolCheck(p probes, name string, missing Status, hint string) Check {
	path, err := p.lookPath(name)
	if err != nil {
		return Check{Name: name, Status: missing, Detail: "not found on PATH", Hint: hint}
	}
	return Check{Name: name, Status: StatusOK, Detail: path}
}

func ocrChecks(ctx context.Context, cfg config.Config, p probes) []Check {
	tess := toolCheck(p, "tesseract", StatusWarn, ocr.InstallHint())
	if tess.Status != StatusOK {
		return []Check{tess}
	}
	langs, err := p.ocrLangs(ctx)
	if err != nil {
		return []Check{tess, {Name: "languages", Status: StatusWarn, Detail: err.Error()}}
	}
	checks := []Check{tess}
	for _, l := range cfg.OCR.Languages {
		c := Check{Name: "language " + l, Status: StatusOK, Detail: "installed"}
		if !slices.Contains(langs, l) {
			c.Status, c.Detail = StatusWarn, "not installed"
			c.Hint = "install the tesseract data for " + l + " or remove it from [ocr] languages"
		}
		checks = append(checks, c)
	}
	return checks
}
