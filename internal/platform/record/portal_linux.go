package record

import (
	"context"
	"errors"
	"fmt"
	"image"
	"log/slog"
	"os"
	"os/exec"
	"strconv"
	"syscall"

	"github.com/godbus/dbus/v5"

	"github.com/Oppossome/goshot/internal/platform/portal"
)

const screenCastIface = "org.freedesktop.portal.ScreenCast"

// portalBackend records through the ScreenCast portal: the desktop shares a
// monitor as a PipeWire stream, which gst-launch encodes. The portal
// session is kept for the whole recording, so resuming after a pause does
// not ask for permission again.
type portalBackend struct {
	conn     *dbus.Conn
	session  dbus.ObjectPath
	node     uint32
	crop     cropBox
	settings Settings
}

func openPortal(ctx context.Context, s Settings, screen image.Rectangle) (Backend, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("connect to session bus: %w", err)
	}
	if _, err := portal.Object(conn).GetProperty(screenCastIface + ".version"); err != nil {
		_ = conn.Close()
		return nil, errors.New("screen recording needs the ScreenCast desktop portal, which this desktop does not provide")
	}
	b := &portalBackend{conn: conn, settings: s}
	if err := b.setup(ctx, screen); err != nil {
		_ = b.Close()
		return nil, err
	}
	return b, nil
}

func (b *portalBackend) setup(ctx context.Context, screen image.Rectangle) error {
	token, err := portal.NewToken()
	if err != nil {
		return err
	}
	res, err := portal.Call(ctx, b.conn, screenCastIface+".CreateSession",
		map[string]dbus.Variant{"session_handle_token": dbus.MakeVariant(token)})
	if err != nil {
		return fmt.Errorf("create screencast session: %w", err)
	}
	switch h := res["session_handle"].Value().(type) {
	case string:
		b.session = dbus.ObjectPath(h)
	case dbus.ObjectPath:
		b.session = h
	default:
		return fmt.Errorf("create screencast session: unexpected handle %T", h)
	}

	cursorMode := uint32(1) // hidden
	if b.settings.Cursor {
		cursorMode = 2 // embedded in the stream
	}
	if _, err := portal.Call(ctx, b.conn, screenCastIface+".SelectSources", map[string]dbus.Variant{
		"types":       dbus.MakeVariant(uint32(1)), // monitors
		"multiple":    dbus.MakeVariant(false),
		"cursor_mode": dbus.MakeVariant(cursorMode),
	}, b.session); err != nil {
		return fmt.Errorf("select screen to record: %w", err)
	}

	res, err = portal.Call(ctx, b.conn, screenCastIface+".Start", nil, b.session, "")
	if err != nil {
		return fmt.Errorf("start screencast: %w", err)
	}
	node, size, err := parseStreams(res["streams"])
	if err != nil {
		return err
	}
	b.node = node
	b.crop = cropFor(b.settings.Region, screen, size)
	slog.Debug("screencast started", "node", node, "stream", size, "crop", b.crop)
	return nil
}

// parseStreams reads the first stream's PipeWire node and size from the
// portal's a(ua{sv}) result.
func parseStreams(v dbus.Variant) (uint32, image.Point, error) {
	var streams []struct {
		Node  uint32
		Props map[string]dbus.Variant
	}
	if err := dbus.Store([]any{v.Value()}, &streams); err != nil {
		return 0, image.Point{}, fmt.Errorf("screencast returned malformed streams: %w", err)
	}
	if len(streams) == 0 {
		return 0, image.Point{}, errors.New("screencast returned no streams")
	}
	s := streams[0]
	var size image.Point
	if sv, ok := s.Props["size"]; ok {
		var wh struct{ W, H int32 }
		if err := dbus.Store([]any{sv.Value()}, &wh); err == nil {
			size = image.Pt(int(wh.W), int(wh.H))
		}
	}
	if size.X <= 0 || size.Y <= 0 {
		return 0, image.Point{}, errors.New("screencast stream has no size")
	}
	return s.Node, size, nil
}

// cropBox is how many stream pixels to remove from each side.
type cropBox struct{ Left, Top, Right, Bottom int }

// cropFor maps region (in screen-image pixels) onto a stream of size
// covering the same screen, which may use a different scale (logical vs
// physical pixels). The remaining area is kept even-sized for H.264.
func cropFor(region, screen image.Rectangle, stream image.Point) cropBox {
	sx := float64(stream.X) / float64(screen.Dx())
	sy := float64(stream.Y) / float64(screen.Dy())
	r := region.Sub(screen.Min)
	left := int(float64(r.Min.X)*sx + 0.5)
	top := int(float64(r.Min.Y)*sy + 0.5)
	w := int(float64(r.Dx())*sx + 0.5)
	h := int(float64(r.Dy())*sy + 0.5)
	w -= w % 2
	h -= h % 2
	clamp := func(v, hi int) int { return max(0, min(v, hi)) }
	left, top = clamp(left, stream.X-2), clamp(top, stream.Y-2)
	w, h = clamp(w, stream.X-left), clamp(h, stream.Y-top)
	w -= w % 2
	h -= h % 2
	return cropBox{Left: left, Top: top, Right: stream.X - left - w, Bottom: stream.Y - top - h}
}

// gstArgs is the gst-launch pipeline recording node from fd 3 into path,
// with the selected PulseAudio sources mixed into an Opus track.
func gstArgs(node uint32, c cropBox, fps int, audio Audio, path string) []string {
	args := []string{
		"-e", "-q",
		"matroskamux", "name=mux", "!", "filesink", "location=" + path,
		"pipewiresrc", "fd=3", "path=" + strconv.FormatUint(uint64(node), 10), "do-timestamp=true", "keepalive-time=1000",
		"!", "videoconvert",
		"!", "videocrop", fmt.Sprintf("left=%d", c.Left), fmt.Sprintf("top=%d", c.Top),
		fmt.Sprintf("right=%d", c.Right), fmt.Sprintf("bottom=%d", c.Bottom),
		"!", "videorate", "!", fmt.Sprintf("video/x-raw,framerate=%d/1", fps),
		"!", "x264enc", "speed-preset=veryfast", "tune=zerolatency",
		"!", "video/x-h264,profile=high",
		"!", "h264parse", "!", "queue", "!", "mux.",
	}
	var sources []string
	if audio.System {
		sources = append(sources, pulseMonitor)
	}
	if audio.Mic {
		sources = append(sources, pulseMic)
	}
	encode := []string{"audioconvert", "!", "audioresample", "!", "opusenc", "!", "queue", "!", "mux."}
	switch len(sources) {
	case 0:
	case 1:
		args = append(args, "pulsesrc", "device="+sources[0], "!")
		args = append(args, encode...)
	default:
		args = append(args, "audiomixer", "name=amix", "!")
		args = append(args, encode...)
		for _, src := range sources {
			args = append(args, "pulsesrc", "device="+src, "!", "audioconvert", "!", "audioresample", "!", "queue", "!", "amix.")
		}
	}
	return args
}

func (b *portalBackend) StartSegment(ctx context.Context, path string) (Segment, error) {
	var fd dbus.UnixFD
	if err := portal.Object(b.conn).CallWithContext(ctx, screenCastIface+".OpenPipeWireRemote", 0,
		b.session, map[string]dbus.Variant{}).Store(&fd); err != nil {
		return nil, fmt.Errorf("open PipeWire stream: %w", err)
	}
	remote := os.NewFile(uintptr(fd), "pipewire")
	defer func() { _ = remote.Close() }() // the child keeps its own copy

	cmd := exec.CommandContext(ctx, "gst-launch-1.0", gstArgs(b.node, b.crop, b.settings.FPS, b.settings.Audio, path)...)
	cmd.ExtraFiles = []*os.File{remote} // becomes fd 3 in the child
	return startProcess(cmd, func(c *exec.Cmd) error {
		// With -e, SIGINT makes gst-launch send EOS and finish the file.
		return c.Process.Signal(syscall.SIGINT) //nolint:wrapcheck // wrapped by Stop
	})
}

func (b *portalBackend) Close() error {
	if b.session != "" {
		if err := b.conn.Object("org.freedesktop.portal.Desktop", b.session).
			Call("org.freedesktop.portal.Session.Close", 0).Err; err != nil {
			slog.Warn("close screencast session", "err", err)
		}
	}
	if err := b.conn.Close(); err != nil {
		return fmt.Errorf("close session bus: %w", err)
	}
	return nil
}
