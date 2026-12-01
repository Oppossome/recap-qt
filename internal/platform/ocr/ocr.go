// Package ocr recognises text in images with the tesseract command-line
// tool.
package ocr

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os/exec"
	"runtime"
	"slices"
	"strings"
)

// ErrMissingTesseract means the tesseract binary is not on PATH.
var ErrMissingTesseract = errors.New("tesseract is not installed")

// Options configures recognition.
type Options struct {
	// Languages are tesseract language codes, e.g. "eng" or "deu".
	Languages []string
}

// InstallHint tells the user how to install tesseract on this OS.
func InstallHint() string {
	if runtime.GOOS == "windows" {
		return "install it from https://github.com/UB-Mannheim/tesseract/wiki and add it to PATH to copy text"
	}
	return "install tesseract (and its language packs) to copy text"
}

// RequireTesseract returns an explicit error when tesseract is missing.
func RequireTesseract() error {
	if _, err := exec.LookPath("tesseract"); err != nil {
		return fmt.Errorf("%w: %s", ErrMissingTesseract, InstallHint())
	}
	return nil
}

// InstalledLanguages lists the languages tesseract can use.
func InstalledLanguages(ctx context.Context) ([]string, error) {
	if err := RequireTesseract(); err != nil {
		return nil, err
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "tesseract", "--list-langs")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("tesseract --list-langs: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return parseLanguages(stdout.String()), nil
}

// parseLanguages reads `tesseract --list-langs` output: a header line
// followed by one language per line.
func parseLanguages(out string) []string {
	var langs []string
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "List of available languages") {
			continue
		}
		langs = append(langs, line)
	}
	return langs
}

// CheckLanguages reports configured languages that are not installed. There
// is no fallback: OCR in the wrong language gives poor results silently.
func CheckLanguages(want, installed []string) error {
	if len(want) == 0 {
		return errors.New("no OCR languages configured")
	}
	var missing []string
	for _, l := range want {
		if !slices.Contains(installed, l) {
			missing = append(missing, l)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return fmt.Errorf("OCR language %s is not installed for tesseract (installed: %s)",
		strings.Join(missing, ", "), strings.Join(installed, ", "))
}

// Recognize finds the text in img.
func Recognize(ctx context.Context, img image.Image, opts Options) (Result, error) {
	if err := RequireTesseract(); err != nil {
		return Result{}, err
	}
	if len(opts.Languages) == 0 {
		return Result{}, errors.New("no OCR languages configured")
	}
	prepared, scale := Preprocess(img)
	var in bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&in, prepared); err != nil {
		return Result{}, fmt.Errorf("encode image for OCR: %w", err)
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "tesseract", "stdin", "stdout", "-l", strings.Join(opts.Languages, "+"), "tsv")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = &in, &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Result{}, ctx.Err() //nolint:wrapcheck // caller checks context errors
		}
		return Result{}, fmt.Errorf("tesseract: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	res, err := ParseTSV(&stdout)
	if err != nil {
		return Result{}, err
	}
	res.scaleBoxes(img.Bounds().Min, scale)
	return res, nil
}
