package capture

import (
	"image/color"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestDecodeKWinRawFormats(t *testing.T) {
	// One row, two pixels, stride padded to 12 bytes.
	cases := []struct {
		name   string
		format uint32
		data   []byte
		want   [2]color.RGBA
	}{
		{
			name:   "ARGB32 premultiplied (BGRA bytes)",
			format: qimageARGB32Premultiplied,
			data:   []byte{30, 20, 10, 255, 0, 0, 64, 128, 0xEE, 0xEE, 0xEE, 0xEE},
			want:   [2]color.RGBA{{10, 20, 30, 255}, {64, 0, 0, 128}},
		},
		{
			name:   "ARGB32 straight alpha gets premultiplied",
			format: qimageARGB32,
			data:   []byte{0, 0, 255, 255, 0, 0, 255, 128, 0, 0, 0, 0},
			want:   [2]color.RGBA{{255, 0, 0, 255}, {128, 0, 0, 128}},
		},
		{
			name:   "RGB32 ignores alpha byte",
			format: qimageRGB32,
			data:   []byte{3, 2, 1, 0, 6, 5, 4, 7, 0, 0, 0, 0},
			want:   [2]color.RGBA{{1, 2, 3, 255}, {4, 5, 6, 255}},
		},
		{
			name:   "RGBA8888 premultiplied",
			format: qimageRGBA8888Premultiplied,
			data:   []byte{1, 2, 3, 255, 4, 5, 6, 200, 0, 0, 0, 0},
			want:   [2]color.RGBA{{1, 2, 3, 255}, {4, 5, 6, 200}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			img, err := decodeKWinRaw(kwinMeta{width: 2, height: 1, stride: 12, format: c.format}, c.data)
			if err != nil {
				t.Fatal(err)
			}
			for x, want := range c.want {
				if got := img.RGBAAt(x, 0); got != want {
					t.Errorf("pixel %d = %v, want %v", x, got, want)
				}
			}
		})
	}
}

func TestDecodeKWinRawRejectsBadInput(t *testing.T) {
	if _, err := decodeKWinRaw(kwinMeta{width: 2, height: 2, stride: 8, format: qimageRGB32}, make([]byte, 8)); err == nil {
		t.Error("short buffer: expected error")
	}
	if _, err := decodeKWinRaw(kwinMeta{width: 2, height: 1, stride: 4, format: qimageRGB32}, make([]byte, 8)); err == nil {
		t.Error("stride too small: expected error")
	}
	if _, err := decodeKWinRaw(kwinMeta{width: 1, height: 1, stride: 4, format: 99}, make([]byte, 4)); err == nil {
		t.Error("unknown format: expected error")
	}
}

func TestParseKWinMeta(t *testing.T) {
	good := map[string]dbus.Variant{
		"type":   dbus.MakeVariant("raw"),
		"width":  dbus.MakeVariant(uint32(10)),
		"height": dbus.MakeVariant(uint32(5)),
		"stride": dbus.MakeVariant(uint32(40)),
		"format": dbus.MakeVariant(uint32(6)),
	}
	m, err := parseKWinMeta(good)
	if err != nil || m != (kwinMeta{10, 5, 40, 6}) {
		t.Fatalf("got %+v, %v", m, err)
	}
	delete(good, "stride")
	if _, err := parseKWinMeta(good); err == nil {
		t.Error("missing field: expected error")
	}
	good["stride"] = dbus.MakeVariant(int32(40))
	if _, err := parseKWinMeta(good); err == nil {
		t.Error("wrong type: expected error")
	}
}
