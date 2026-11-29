package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/gui/overlay"
	"github.com/Oppossome/goshot/internal/platform/clipboard"
	"github.com/Oppossome/goshot/internal/platform/notify"
	"github.com/Oppossome/goshot/internal/platform/ocr"
)

// ErrNoText means OCR found no text; nothing was copied.
var ErrNoText = errors.New("no text found")

// OCROptions configures a text capture.
type OCROptions struct {
	Config config.Config
}

// OCR opens the capture screen in Text mode: the user selects an area and
// its text is recognised and copied. It returns the text (empty if the
// user switched to another mode). It must run inside ui.Run because it
// opens windows.
func OCR(ctx context.Context, opts OCROptions) (string, error) {
	// Fail before the capture screen, not after the user has selected an
	// area.
	if _, err := ocrLanguages(ctx, opts.Config); err != nil {
		return "", err
	}
	res, err := Interactive(ctx, InteractiveOptions{CaptureAreaOptions: CaptureAreaOptions{Config: opts.Config}, Mode: overlay.ModeText})
	return res.Text, err
}

// ocrLanguages returns the configured languages once tesseract and every
// language are known to be installed.
func ocrLanguages(ctx context.Context, cfg config.Config) ([]string, error) {
	installed, err := ocr.InstalledLanguages(ctx)
	if err != nil {
		return nil, err
	}
	if err := ocr.CheckLanguages(cfg.OCR.Languages, installed); err != nil {
		return nil, err
	}
	return cfg.OCR.Languages, nil
}

// copyText recognises the text in img, copies it and shows a notification
// with its first line. Empty results are reported, not copied (ErrNoText).
func copyText(ctx context.Context, cfg config.Config, img image.Image) (string, error) {
	langs, err := ocrLanguages(ctx, cfg)
	if err != nil {
		return "", err
	}
	res, err := ocr.Recognize(ctx, img, ocr.Options{Languages: langs})
	if err != nil {
		return "", err
	}
	text := res.Text()
	if strings.TrimSpace(text) == "" {
		notifyInfo(ctx, "No text found", "Nothing was copied.")
		return "", ErrNoText
	}
	if err := clipboard.WriteText(ctx, text); err != nil {
		return "", fmt.Errorf("copy text: %w", err)
	}
	notifyInfo(ctx, textSummary(text), firstLine(text))
	return text, nil
}

// textSummary is the notification title for copied text.
func textSummary(text string) string {
	n := utf8.RuneCountInString(text)
	if n == 1 {
		return "Copied 1 character"
	}
	return fmt.Sprintf("Copied %d characters", n)
}

// firstLine is the text's first line, shortened for a notification.
func firstLine(text string) string {
	line, _, _ := strings.Cut(text, "\n")
	const maxRunes = 80
	if utf8.RuneCountInString(line) > maxRunes {
		line = string([]rune(line)[:maxRunes]) + "…"
	}
	return line
}

// ocrStatus runs copyText for the pin's Copy Text and returns a short
// status message.
func ocrStatus(cfg config.Config) func(ctx context.Context, img image.Image) (string, error) {
	return func(ctx context.Context, img image.Image) (string, error) {
		text, err := copyText(ctx, cfg, img)
		switch {
		case errors.Is(err, ErrNoText):
			return "No text found", nil
		case err != nil:
			return "", err
		}
		return textSummary(text), nil
	}
}

func notifyInfo(ctx context.Context, summary, body string) {
	err := notify.Send(ctx, notify.Notification{Summary: summary, Body: body, Urgency: notify.Normal})
	switch {
	case err == nil:
	case errors.Is(err, notify.ErrUnsupported):
		slog.Info(summary, "detail", body)
	default:
		slog.Warn("could not show notification", "err", err)
	}
}
