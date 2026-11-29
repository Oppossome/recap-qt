package capture

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"

	"github.com/godbus/dbus/v5"
)

const (
	kwinBus   = "org.kde.KWin"
	kwinPath  = dbus.ObjectPath("/org/kde/KWin/ScreenShot2")
	kwinIface = "org.kde.KWin.ScreenShot2"
)

// kwinCapturer uses KWin's ScreenShot2 interface: silent, native-resolution
// captures on KDE Plasma (Wayland and X11).
type kwinCapturer struct {
	conn *dbus.Conn
}

func newKWinCapturer() (*kwinCapturer, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect to session bus: %w", err)
	}
	return &kwinCapturer{conn: conn}, nil
}

func (k *kwinCapturer) Name() string { return "kwin" }

func (k *kwinCapturer) Close() error { return k.conn.Close() }

func (k *kwinCapturer) Windows(context.Context) ([]Window, error) {
	// KWin does not expose window geometry over D-Bus; window mode uses
	// CaptureInteractive instead (added with the overlay milestone).
	return nil, ErrUnsupported
}

func (k *kwinCapturer) CaptureScreens(ctx context.Context) ([]Shot, error) {
	opts := map[string]dbus.Variant{
		"include-cursor":    dbus.MakeVariant(false),
		"native-resolution": dbus.MakeVariant(true),
	}
	img, err := k.call(ctx, "CaptureWorkspace", opts)
	if err != nil {
		return nil, err
	}
	return []Shot{{Bounds: img.Rect, Image: img}}, nil
}

// call invokes a ScreenShot2 method whose last argument is a pipe that KWin
// writes raw pixel data into, and decodes the result.
func (k *kwinCapturer) call(ctx context.Context, method string, opts map[string]dbus.Variant, args ...any) (*image.RGBA, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("create pipe: %w", err)
	}
	defer func() { _ = r.Close() }()

	// KWin writes asynchronously after replying, and may block on a full
	// pipe, so read concurrently.
	type readResult struct {
		data []byte
		err  error
	}
	readDone := make(chan readResult, 1)
	go func() {
		data, err := io.ReadAll(r)
		readDone <- readResult{data, err}
	}()

	var results map[string]dbus.Variant
	callArgs := append(append([]any{}, args...), opts, dbus.UnixFD(w.Fd()))
	callErr := k.conn.Object(kwinBus, kwinPath).
		CallWithContext(ctx, kwinIface+"."+method, 0, callArgs...).Store(&results)
	// Our copy of the write end must be closed for the reader to see EOF.
	_ = w.Close()
	if callErr != nil {
		return nil, kwinError(method, callErr)
	}

	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("read kwin screenshot: %w", ctx.Err())
	case res := <-readDone:
		if res.err != nil {
			return nil, fmt.Errorf("read kwin screenshot: %w", res.err)
		}
		meta, err := parseKWinMeta(results)
		if err != nil {
			return nil, err
		}
		return decodeKWinRaw(meta, res.data)
	}
}

func kwinError(method string, err error) error {
	var dbusErr dbus.Error
	if errors.As(err, &dbusErr) && dbusErr.Name == "org.kde.KWin.ScreenShot2.Error.NoAuthorized" {
		return ErrKWinNotAuthorized
	}
	return fmt.Errorf("kwin %s: %w", method, err)
}

// QImage::Format values KWin may report.
const (
	qimageRGB32                 uint32 = 4
	qimageARGB32                uint32 = 5
	qimageARGB32Premultiplied   uint32 = 6
	qimageRGBX8888              uint32 = 16
	qimageRGBA8888              uint32 = 17
	qimageRGBA8888Premultiplied uint32 = 18
)

type kwinMeta struct {
	width, height, stride, format uint32
}

func parseKWinMeta(results map[string]dbus.Variant) (kwinMeta, error) {
	if t, ok := results["type"]; ok && t.Value() != "raw" {
		return kwinMeta{}, fmt.Errorf("kwin screenshot: unsupported type %v", t.Value())
	}
	var m kwinMeta
	fields := []struct {
		key string
		dst *uint32
	}{{"width", &m.width}, {"height", &m.height}, {"stride", &m.stride}, {"format", &m.format}}
	for _, f := range fields {
		v, ok := results[f.key]
		if !ok {
			return kwinMeta{}, fmt.Errorf("kwin screenshot: missing %q", f.key)
		}
		n, ok := v.Value().(uint32)
		if !ok {
			return kwinMeta{}, fmt.Errorf("kwin screenshot: %q has type %T", f.key, v.Value())
		}
		*f.dst = n
	}
	return m, nil
}

// decodeKWinRaw converts KWin's raw QImage buffer into an image.RGBA, which
// stores alpha-premultiplied colour.
// The 32-bit ARGB formats are stored little-endian, i.e. as B,G,R,A bytes.
func decodeKWinRaw(m kwinMeta, data []byte) (*image.RGBA, error) {
	if m.width == 0 || m.height == 0 || m.stride < m.width*4 {
		return nil, fmt.Errorf("kwin screenshot: invalid geometry %dx%d stride %d", m.width, m.height, m.stride)
	}
	if need := uint64(m.stride) * uint64(m.height); uint64(len(data)) < need {
		return nil, fmt.Errorf("kwin screenshot: got %d bytes, need %d", len(data), need)
	}
	var bgr, premultiplied, opaque bool
	switch m.format {
	case qimageRGB32:
		bgr, opaque = true, true
	case qimageARGB32:
		bgr = true
	case qimageARGB32Premultiplied:
		bgr, premultiplied = true, true
	case qimageRGBX8888:
		opaque = true
	case qimageRGBA8888:
	case qimageRGBA8888Premultiplied:
		premultiplied = true
	default:
		return nil, fmt.Errorf("kwin screenshot: unsupported QImage format %d", m.format)
	}

	w, h, stride := int(m.width), int(m.height), int(m.stride)
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		src := data[y*stride : y*stride+w*4]
		dst := img.Pix[y*img.Stride : y*img.Stride+w*4]
		for x := 0; x < w*4; x += 4 {
			r, g, b, a := src[x], src[x+1], src[x+2], src[x+3]
			if bgr {
				r, b = b, r
			}
			if opaque {
				a = 255
			} else if !premultiplied && a != 255 {
				r, g, b = premultiply(r, a), premultiply(g, a), premultiply(b, a)
			}
			dst[x], dst[x+1], dst[x+2], dst[x+3] = r, g, b, a
		}
	}
	return img, nil
}

func premultiply(c, a uint8) uint8 {
	return uint8((uint32(c)*uint32(a) + 127) / 255)
}
