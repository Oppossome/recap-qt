package clipboard

import (
	"encoding/binary"
	"testing"
	"unicode/utf16"
)

func TestURIList(t *testing.T) {
	got := uriList([]string{"/home/me/My Videos/rec #1.mp4"})
	if want := "file:///home/me/My%20Videos/rec%20%231.mp4\r\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestDropFiles(t *testing.T) {
	b := dropFiles([]string{`C:\a.mp4`, `C:\b.gif`})
	if binary.LittleEndian.Uint32(b[0:]) != 20 || binary.LittleEndian.Uint32(b[16:]) != 1 {
		t.Fatalf("bad header % x", b[:20])
	}
	units := make([]uint16, (len(b)-20)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(b[20+2*i:])
	}
	want := append(append(append(utf16.Encode([]rune(`C:\a.mp4`)), 0), append(utf16.Encode([]rune(`C:\b.gif`)), 0)...), 0)
	if len(units) != len(want) {
		t.Fatalf("got %d units, want %d", len(units), len(want))
	}
	for i := range want {
		if units[i] != want[i] {
			t.Fatalf("unit %d = %d, want %d", i, units[i], want[i])
		}
	}
}
