package clipboard

import (
	"encoding/binary"
	"net/url"
	"path/filepath"
	"unicode/utf16"
)

// uriList renders absolute paths as a text/uri-list (RFC 2483).
func uriList(paths []string) string {
	var s string
	for _, p := range paths {
		u := url.URL{Scheme: "file", Path: filepath.ToSlash(p)}
		s += u.String() + "\r\n"
	}
	return s
}

// dropFiles builds a Windows CF_HDROP payload: a DROPFILES header followed
// by NUL-separated UTF-16 paths and a final NUL.
func dropFiles(paths []string) []byte {
	const headerSize = 20
	out := make([]byte, headerSize)
	binary.LittleEndian.PutUint32(out[0:], headerSize) // pFiles: offset of the list
	binary.LittleEndian.PutUint32(out[16:], 1)         // fWide: UTF-16
	put := func(units []uint16) {
		for _, u := range units {
			out = binary.LittleEndian.AppendUint16(out, u)
		}
	}
	for _, p := range paths {
		put(utf16.Encode([]rune(p)))
		put([]uint16{0})
	}
	put([]uint16{0})
	return out
}
