package capture

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
)

// x11Capturer reads screen contents straight from the X server.
type x11Capturer struct {
	conn *xgb.Conn
	root xproto.Window
}

func newX11Capturer() (*x11Capturer, error) {
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, fmt.Errorf("connect to X server: %w", err)
	}
	if err := randr.Init(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("init RandR extension: %w", err)
	}
	return &x11Capturer{conn: conn, root: xproto.Setup(conn).DefaultScreen(conn).Root}, nil
}

func (x *x11Capturer) Name() string { return "x11" }

func (x *x11Capturer) Close() error {
	x.conn.Close()
	return nil
}

func (x *x11Capturer) CaptureScreens(context.Context) ([]Shot, error) {
	monitors, err := x.monitors()
	if err != nil {
		return nil, err
	}
	shots := make([]Shot, 0, len(monitors))
	for _, m := range monitors {
		img, err := x.grab(m.bounds)
		if err != nil {
			return nil, fmt.Errorf("capture %s: %w", m.name, err)
		}
		shots = append(shots, Shot{Name: m.name, Bounds: m.bounds, Image: img})
	}
	return shots, nil
}

type x11Monitor struct {
	name   string
	bounds image.Rectangle
}

func (x *x11Capturer) monitors() ([]x11Monitor, error) {
	reply, err := randr.GetMonitors(x.conn, x.root, true).Reply()
	if err != nil {
		return nil, fmt.Errorf("randr GetMonitors: %w", err)
	}
	monitors := make([]x11Monitor, 0, len(reply.Monitors))
	for _, m := range reply.Monitors {
		name := fmt.Sprintf("monitor-%d", len(monitors))
		if atom, err := xproto.GetAtomName(x.conn, m.Name).Reply(); err == nil {
			name = atom.Name
		}
		r := image.Rect(int(m.X), int(m.Y), int(m.X)+int(m.Width), int(m.Y)+int(m.Height))
		monitors = append(monitors, x11Monitor{name: name, bounds: r})
	}
	if len(monitors) == 0 {
		// No RandR monitors (e.g. Xvfb): capture the whole root window.
		geo, err := xproto.GetGeometry(x.conn, xproto.Drawable(x.root)).Reply()
		if err != nil {
			return nil, fmt.Errorf("root geometry: %w", err)
		}
		monitors = append(monitors, x11Monitor{name: "root", bounds: image.Rect(0, 0, int(geo.Width), int(geo.Height))})
	}
	return monitors, nil
}

func (x *x11Capturer) grab(r image.Rectangle) (*image.RGBA, error) {
	reply, err := xproto.GetImage(x.conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.root),
		int16(r.Min.X), int16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()), 0xffffffff).Reply()
	if err != nil {
		return nil, fmt.Errorf("GetImage: %w", err)
	}
	if reply.Depth != 24 && reply.Depth != 32 {
		return nil, fmt.Errorf("unsupported X visual depth %d", reply.Depth)
	}
	return decodeBGRX(reply.Data, r.Dx(), r.Dy())
}

// decodeBGRX converts 32 bits-per-pixel little-endian xRGB data into RGBA.
func decodeBGRX(data []byte, w, h int) (*image.RGBA, error) {
	if len(data) < w*h*4 {
		return nil, errors.New("x11 image data shorter than expected")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := 0; i < w*h*4; i += 4 {
		img.Pix[i] = data[i+2]
		img.Pix[i+1] = data[i+1]
		img.Pix[i+2] = data[i]
		img.Pix[i+3] = 255
	}
	return img, nil
}

func (x *x11Capturer) Windows(context.Context) ([]Window, error) {
	stacking, err := x.atom("_NET_CLIENT_LIST_STACKING")
	if err != nil {
		return nil, err
	}
	prop, err := xproto.GetProperty(x.conn, false, x.root, stacking, xproto.AtomWindow, 0, 1<<16).Reply()
	if err != nil {
		return nil, fmt.Errorf("read _NET_CLIENT_LIST_STACKING: %w", err)
	}
	ids := make([]xproto.Window, 0, len(prop.Value)/4)
	for i := 0; i+4 <= len(prop.Value); i += 4 {
		ids = append(ids, xproto.Window(xgb.Get32(prop.Value[i:])))
	}
	windows := make([]Window, 0, len(ids))
	// The property lists bottom-to-top; we return topmost first.
	for i := len(ids) - 1; i >= 0; i-- {
		w, ok, err := x.window(ids[i])
		if err != nil {
			return nil, err
		}
		if ok {
			windows = append(windows, w)
		}
	}
	return windows, nil
}

func (x *x11Capturer) window(id xproto.Window) (Window, bool, error) {
	attrs, err := xproto.GetWindowAttributes(x.conn, id).Reply()
	if err != nil || attrs.MapState != xproto.MapStateViewable {
		return Window{}, false, nil //nolint:nilerr // windows can vanish between list and query
	}
	geo, err := xproto.GetGeometry(x.conn, xproto.Drawable(id)).Reply()
	if err != nil {
		return Window{}, false, nil //nolint:nilerr // see above
	}
	pos, err := xproto.TranslateCoordinates(x.conn, id, x.root, 0, 0).Reply()
	if err != nil {
		return Window{}, false, nil //nolint:nilerr // see above
	}
	title, err := x.stringProp(id, "_NET_WM_NAME")
	if err != nil {
		return Window{}, false, err
	}
	class, err := x.stringProp(id, "WM_CLASS")
	if err != nil {
		return Window{}, false, err
	}
	bounds := image.Rect(int(pos.DstX), int(pos.DstY), int(pos.DstX)+int(geo.Width), int(pos.DstY)+int(geo.Height))
	return Window{ID: uint64(id), Title: title, AppID: wmClassName(class), Bounds: bounds}, true, nil
}

func (x *x11Capturer) atom(name string) (xproto.Atom, error) {
	reply, err := xproto.InternAtom(x.conn, true, uint16(len(name)), name).Reply()
	if err != nil {
		return 0, fmt.Errorf("intern atom %s: %w", name, err)
	}
	if reply.Atom == xproto.AtomNone {
		return 0, fmt.Errorf("atom %s not present: window manager is not EWMH compliant", name)
	}
	return reply.Atom, nil
}

func (x *x11Capturer) stringProp(id xproto.Window, name string) (string, error) {
	atom, err := xproto.InternAtom(x.conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		return "", fmt.Errorf("intern atom %s: %w", name, err)
	}
	prop, err := xproto.GetProperty(x.conn, false, id, atom.Atom, xproto.GetPropertyTypeAny, 0, 1024).Reply()
	if err != nil {
		return "", nil //nolint:nilerr // property may be absent or window gone
	}
	return string(prop.Value), nil
}

// wmClassName returns the class part of a WM_CLASS value ("instance\0class\0").
func wmClassName(s string) string {
	parts := strings.Split(strings.TrimRight(s, "\x00"), "\x00")
	return parts[len(parts)-1]
}
