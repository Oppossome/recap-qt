// Package output decides where captures are written and encodes them.
package output

import (
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Format is an image file format recap-qt can write.
type Format string

// Supported formats.
const (
	FormatPNG  Format = "png"
	FormatJPEG Format = "jpeg"
)

// FormatFromPath infers the format from a file extension.
func FormatFromPath(path string) (Format, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png":
		return FormatPNG, nil
	case ".jpg", ".jpeg":
		return FormatJPEG, nil
	default:
		return "", fmt.Errorf("unsupported image extension %q (use .png, .jpg or .jpeg)", filepath.Ext(path))
	}
}

// Extension returns the canonical file extension, including the dot.
func (f Format) Extension() string {
	if f == FormatJPEG {
		return ".jpg"
	}
	return ".png"
}

// DefaultDir returns the user's screenshot folder: $XDG_PICTURES_DIR (or
// ~/Pictures) /Screenshots. The folder is not created.
func DefaultDir() (string, error) {
	pictures := os.Getenv("XDG_PICTURES_DIR")
	if pictures == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("find home directory: %w", err)
		}
		pictures = filepath.Join(home, "Pictures")
	}
	return filepath.Join(pictures, "Screenshots"), nil
}

// Filename builds a timestamped name such as "recap-qt_2026-11-28_15-04-05.png".
func Filename(now time.Time, f Format) string {
	return "recap-qt_" + now.Format("2006-01-02_15-04-05") + f.Extension()
}

// Save encodes img to path (format chosen by extension), creating parent
// directories as needed. It refuses to overwrite an existing file.
func Save(path string, img image.Image) error {
	format, err := FormatFromPath(path)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("create %s: %w", path, err)
	}
	if err := encode(f, img, format); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("close %s: %w", path, err)
	}
	return nil
}

func encode(f *os.File, img image.Image, format Format) error {
	if format == FormatJPEG {
		return jpeg.Encode(f, img, &jpeg.Options{Quality: 92})
	}
	return png.Encode(f, img)
}

// ParseFormat validates a format name ("png", "jpeg"/"jpg").
func ParseFormat(s string) (Format, error) {
	switch strings.ToLower(s) {
	case "png":
		return FormatPNG, nil
	case "jpeg", "jpg":
		return FormatJPEG, nil
	default:
		return "", fmt.Errorf("unsupported image format %q (use png or jpeg)", s)
	}
}
