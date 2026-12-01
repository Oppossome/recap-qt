package capture

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg" // portals may return JPEG
	_ "image/png"  // portals usually return PNG
	"log/slog"
	"net/url"
	"os"

	"github.com/godbus/dbus/v5"

	"github.com/Oppossome/recap-qt/internal/platform/portal"
)

// portalCapturer uses org.freedesktop.portal.Screenshot. It works on any
// Wayland desktop with xdg-desktop-portal, but returns the whole desktop as
// one image and cannot list windows.
type portalCapturer struct {
	conn *dbus.Conn
}

func newPortalCapturer() (*portalCapturer, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect to session bus: %w", err)
	}
	return &portalCapturer{conn: conn}, nil
}

func (p *portalCapturer) Name() string { return "portal" }

func (p *portalCapturer) Close() error { return p.conn.Close() }

func (p *portalCapturer) Windows(context.Context) ([]Window, error) {
	return nil, ErrUnsupported
}

func (p *portalCapturer) CaptureScreens(ctx context.Context) ([]Shot, error) {
	results, err := portal.Call(ctx, p.conn, "org.freedesktop.portal.Screenshot.Screenshot",
		map[string]dbus.Variant{"interactive": dbus.MakeVariant(false)}, "")
	if err != nil {
		return nil, fmt.Errorf("portal screenshot: %w", err)
	}
	uriVar, ok := results["uri"]
	if !ok {
		return nil, errors.New("portal screenshot: response has no uri")
	}
	uri, ok := uriVar.Value().(string)
	if !ok {
		return nil, fmt.Errorf("portal screenshot: uri has type %T", uriVar.Value())
	}
	path, err := fileURIPath(uri)
	if err != nil {
		return nil, err
	}
	img, err := loadAndRemove(path)
	if err != nil {
		return nil, err
	}
	return []Shot{{Bounds: img.Rect, Image: img}}, nil
}

func fileURIPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", fmt.Errorf("parse screenshot uri %q: %w", uri, err)
	}
	if u.Scheme != "file" || u.Path == "" {
		return "", fmt.Errorf("screenshot uri %q is not a local file", uri)
	}
	return u.Path, nil
}

// loadAndRemove decodes the image the portal wrote on our behalf and deletes
// it, since recap-qt saves captures itself according to its own settings.
func loadAndRemove(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open portal screenshot: %w", err)
	}
	decoded, _, err := image.Decode(f)
	_ = f.Close()
	if err != nil {
		return nil, fmt.Errorf("decode portal screenshot %s: %w", path, err)
	}
	if err := os.Remove(path); err != nil {
		slog.Warn("could not remove temporary portal screenshot", "path", path, "err", err)
	}
	return toRGBA(decoded), nil
}

func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok && rgba.Rect.Min == (image.Point{}) {
		return rgba
	}
	b := img.Bounds()
	out := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(out, out.Rect, img, b.Min, draw.Src)
	return out
}
