package app

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/platform/capture"
)

// fakeProbes finds every tool in tools and opens every backend except broken.
//
//nolint:unparam // env is set only by the Linux tests; Windows builds see nil.
func fakeProbes(env map[string]string, tools []string, broken capture.Backend) probes {
	return probes{
		env: func(k string) string { return env[k] },
		lookPath: func(name string) (string, error) {
			for _, t := range tools {
				if t == name {
					return "/usr/bin/" + name, nil
				}
			}
			return "", errors.New("not found")
		},
		run:       func(context.Context, string, ...string) ([]byte, error) { return nil, nil },
		ocrLangs:  func(context.Context) ([]string, error) { return []string{"eng", "osd"}, nil },
		autoChain: func() []capture.Backend { return []capture.Backend{capture.BackendX11} },
		openCapture: func(b capture.Backend) error {
			if b == broken {
				return errors.New("cannot open display")
			}
			return nil
		},
		platform: testPlatformProbes(),
	}
}

func TestReportWrite(t *testing.T) {
	r := Report{
		{Title: "Tools", Checks: []Check{
			{Name: "ffmpeg", Status: StatusOK, Detail: "/usr/bin/ffmpeg", Hint: "hidden when ok"},
			{Name: "tesseract", Status: StatusWarn, Detail: "not found on PATH", Hint: "install tesseract"},
		}},
		{Title: "Session", Checks: []Check{{Name: "desktop", Status: StatusInfo, Detail: "KDE"}}},
	}
	var b bytes.Buffer
	if err := r.Write(&b); err != nil {
		t.Fatal(err)
	}
	want := `Tools
  [ok  ] ffmpeg: /usr/bin/ffmpeg
  [warn] tesseract: not found on PATH
         -> install tesseract

Session
  [--  ] desktop: KDE
`
	if b.String() != want {
		t.Fatalf("got:\n%s\nwant:\n%s", b.String(), want)
	}
	if r.Failed() {
		t.Fatal("warnings must not fail the report")
	}
	r[0].Checks[1].Status = StatusFail
	if !r.Failed() {
		t.Fatal("a failed check must fail the report")
	}
}

func TestOCRChecksReportMissingLanguage(t *testing.T) {
	cfg := config.Default()
	cfg.OCR.Languages = []string{"eng", "deu"}
	checks := ocrChecks(context.Background(), cfg, fakeProbes(nil, []string{"tesseract"}, ""))
	if len(checks) != 3 || checks[1].Status != StatusOK || checks[2].Status != StatusWarn {
		t.Fatalf("checks = %+v", checks)
	}
}

func TestOCRChecksWithoutTesseract(t *testing.T) {
	checks := ocrChecks(context.Background(), config.Default(), fakeProbes(nil, nil, ""))
	if len(checks) != 1 || checks[0].Status != StatusWarn || !strings.Contains(checks[0].Hint, "tesseract") {
		t.Fatalf("checks = %+v", checks)
	}
}

func TestCaptureChecksFailWhenNoBackendOpens(t *testing.T) {
	checks := captureChecks(config.Default(), fakeProbes(nil, nil, capture.BackendX11))
	last := checks[len(checks)-1]
	if last.Status != StatusFail {
		t.Fatalf("checks = %+v", checks)
	}
	if checks := captureChecks(config.Default(), fakeProbes(nil, nil, "")); Report([]Section{{Checks: checks}}).Failed() {
		t.Fatalf("working backend reported as failed: %+v", checks)
	}
}
