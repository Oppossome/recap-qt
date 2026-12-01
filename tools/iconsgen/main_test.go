package main

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// TestCommittedIconsAreCurrent fails when the committed icons no longer
// match appinfo.Icon. Regenerate them with `go run ./tools/iconsgen`.
func TestCommittedIconsAreCurrent(t *testing.T) {
	files, err := generate()
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join("..", "..")
	for rel, want := range files {
		got, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Errorf("%s: %v (run go run ./tools/iconsgen)", rel, err)
			continue
		}
		if !bytes.Equal(got, want) {
			t.Errorf("%s is out of date (run go run ./tools/iconsgen)", rel)
		}
	}
}

func TestICOHeader(t *testing.T) {
	ico, err := iconICO([]int{16, 256})
	if err != nil {
		t.Fatal(err)
	}
	le := binary.LittleEndian
	if le.Uint16(ico[2:]) != 1 || le.Uint16(ico[4:]) != 2 {
		t.Fatalf("header = %v", ico[:6])
	}
	if ico[6] != 16 || ico[6+16] != 0 {
		t.Fatalf("entry widths = %d, %d; want 16 and 0 (256)", ico[6], ico[6+16])
	}
	first := le.Uint32(ico[6+12:])
	if first != 6+2*16 || !bytes.HasPrefix(ico[first:], []byte("\x89PNG")) {
		t.Fatalf("first image offset %d does not point at a PNG", first)
	}
	if _, err := iconICO([]int{512}); err == nil {
		t.Fatal("512px ico entry accepted")
	}
}
