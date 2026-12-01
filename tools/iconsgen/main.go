// Command iconsgen writes recap-qt's packaged icons from the drawing code in
// internal/appinfo, so the tray, the desktop and Windows share one source:
//
//	packaging/icons/hicolor/<n>x<n>/apps/<app id>.png
//	packaging/windows/recap-qt.ico
//
// The outputs are generated files; never edit them by hand. Run it from the
// repository root after changing appinfo.Icon:
//
//	go run ./tools/iconsgen
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"github.com/Oppossome/recap-qt/internal/appinfo"
)

// themeSizes are the hicolor icon theme sizes packages install.
var themeSizes = []int{16, 22, 24, 32, 48, 64, 128, 256, 512}

// icoSizes are the sizes embedded in the Windows .ico (256 is the maximum).
var icoSizes = []int{16, 24, 32, 48, 64, 256}

func main() {
	root := flag.String("root", ".", "repository root to write into")
	flag.Parse()
	if err := run(*root); err != nil {
		fmt.Fprintln(os.Stderr, "iconsgen:", err)
		os.Exit(1)
	}
}

func run(root string) error {
	files, err := generate()
	if err != nil {
		return err
	}
	for rel, data := range files {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
		}
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}
	}
	return nil
}

// generate returns every output file keyed by its path relative to the
// repository root.
func generate() (map[string][]byte, error) {
	files := make(map[string][]byte, len(themeSizes)+1)
	for _, size := range themeSizes {
		data, err := iconPNG(size)
		if err != nil {
			return nil, err
		}
		rel := filepath.Join("packaging", "icons", "hicolor", fmt.Sprintf("%dx%d", size, size), "apps", appinfo.ID+".png")
		files[rel] = data
	}
	ico, err := iconICO(icoSizes)
	if err != nil {
		return nil, err
	}
	files[filepath.Join("packaging", "windows", "recap-qt.ico")] = ico
	return files, nil
}

func iconPNG(size int) ([]byte, error) {
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&b, appinfo.Icon(size)); err != nil {
		return nil, fmt.Errorf("encode %dpx icon: %w", size, err)
	}
	return b.Bytes(), nil
}

// iconICO builds a .ico whose entries are PNG images (supported since
// Windows Vista).
func iconICO(sizes []int) ([]byte, error) {
	const headerSize, entrySize = 6, 16
	images := make([][]byte, len(sizes))
	for i, size := range sizes {
		if size > 256 {
			return nil, fmt.Errorf("ico entries are at most 256px, got %d", size)
		}
		data, err := iconPNG(size)
		if err != nil {
			return nil, err
		}
		images[i] = data
	}
	var b bytes.Buffer
	le := binary.LittleEndian
	b.Write(le.AppendUint16(nil, 0))                  // reserved
	b.Write(le.AppendUint16(nil, 1))                  // type: icon
	b.Write(le.AppendUint16(nil, uint16(len(sizes)))) //nolint:gosec // a handful of sizes
	offset := headerSize + entrySize*len(sizes)
	for i, size := range sizes {
		dim := byte(size % 256) // 0 means 256
		b.Write([]byte{dim, dim, 0, 0})
		b.Write(le.AppendUint16(nil, 1))                      // colour planes
		b.Write(le.AppendUint16(nil, 32))                     // bits per pixel
		b.Write(le.AppendUint32(nil, uint32(len(images[i])))) //nolint:gosec // small images
		b.Write(le.AppendUint32(nil, uint32(offset)))         //nolint:gosec // small images
		offset += len(images[i])
	}
	for _, img := range images {
		b.Write(img)
	}
	return b.Bytes(), nil
}
