package record

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/Oppossome/recap-qt/internal/platform/portal"
)

const screenCastIface = "org.freedesktop.portal.ScreenCast"

// portalBackend records through the ScreenCast portal: the desktop shares a
// monitor as a PipeWire stream, which gst-launch encodes. The portal
// session is kept for the whole recording, so resuming after a pause does
// not ask for permission again.
type portalBackend struct {
	conn    *dbus.Conn
	session dbus.ObjectPath
	node    uint32
	crop    cropBox
	// pxPerUnit is frame pixels per compositor unit: the probed frame
	// size over the size the portal reports.
	pxPerUnit float64
	settings  Settings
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
	node, reported, err := parseStreams(res["streams"])
	if err != nil {
		return err
	}
	b.node = node
	// The portal reports the stream size in compositor (logical) pixels,
	// but KWin sends frames in physical pixels; with fractional scaling a
	// crop computed from the reported size cuts the wrong area at an odd
	// size, which x264 rejects. Crop against the frames themselves.
	size, err := b.probeFrameSize(ctx)
	if err != nil {
		return err
	}
	b.crop = cropFor(b.settings.Region, screen, size)
	b.pxPerUnit = float64(size.X) / float64(reported.X)
	slog.Debug("screencast started", "node", node, "reported", reported, "frames", size, "crop", b.crop)
	return nil
}

// probeTimeout bounds waiting for the first frame of the stream.
const probeTimeout = 10 * time.Second

// probeFrameSize reads one frame from the stream and returns its size.
func (b *portalBackend) probeFrameSize(ctx context.Context) (image.Point, error) {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	remote, err := b.openRemote(ctx)
	if err != nil {
		return image.Point{}, err
	}
	defer func() { _ = remote.Close() }()

	// gst-launch prints the negotiated caps and keeps running; it is
	// killed once they are read, since pipewiresrc can hang shutting down.
	cmd := exec.CommandContext(ctx, "gst-launch-1.0", "-v",
		"pipewiresrc", "fd=3", "path="+strconv.FormatUint(uint64(b.node), 10), "keepalive-time=1000",
		// System-memory frames, as videoconvert takes in the recording; with
		// ANY caps pipewiresrc tries DMA-BUF, which can fail to negotiate.
		"!", "capsfilter", "caps=video/x-raw", "!", "fakesink")
	cmd.ExtraFiles = []*os.File{remote}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return image.Point{}, fmt.Errorf("read screen recording frame size: %w", err)
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return image.Point{}, fmt.Errorf("read screen recording frame size: start gst-launch: %w", err)
	}
	size, detail, found := scanCapsSize(out)
	_ = cmd.Process.Kill() // done either way; Wait reaps it
	waitErr := cmd.Wait()
	switch {
	case found:
		return size, nil
	case ctx.Err() != nil:
		return image.Point{}, fmt.Errorf("read screen recording frame size: no frame within %v: %s", probeTimeout, detail)
	default:
		return image.Point{}, fmt.Errorf("read screen recording frame size: gst-launch stopped without a frame size: %s: %w", detail, waitErr)
	}
}

// scanCapsSize reads gst-launch -v output until a caps line carries a
// fixed frame size. detail explains a failure: the first ERROR line, or
// else the last non-empty line.
func scanCapsSize(r io.Reader) (size image.Point, detail string, ok bool) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var firstErr, last string
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if s, found := parseCapsSize(line); found {
			return s, "", true
		}
		if firstErr == "" && strings.HasPrefix(line, "ERROR") {
			firstErr = line
		}
		if line != "" {
			last = line
		}
	}
	switch {
	case firstErr != "":
		return image.Point{}, firstErr, false
	case sc.Err() != nil:
		return image.Point{}, "read gst-launch output: " + sc.Err().Error(), false
	default:
		return image.Point{}, last, false
	}
}

// Fixed sizes in a gst-launch -v caps line; ranges such as
// width=(int)[ 1, 16384 ] do not match. Other fields may sit between them.
var (
	capsWidthPattern  = regexp.MustCompile(`\bwidth=\(int\)(\d+)`)
	capsHeightPattern = regexp.MustCompile(`\bheight=\(int\)(\d+)`)
)

// parseCapsSize returns the fixed frame size in a gst-launch -v caps line.
func parseCapsSize(line string) (image.Point, bool) {
	if !strings.Contains(line, "caps =") {
		return image.Point{}, false
	}
	mw := capsWidthPattern.FindStringSubmatch(line)
	mh := capsHeightPattern.FindStringSubmatch(line)
	if mw == nil || mh == nil {
		return image.Point{}, false
	}
	w, errW := strconv.Atoi(mw[1])
	h, errH := strconv.Atoi(mh[1])
	if errW != nil || errH != nil || w <= 0 || h <= 0 {
		return image.Point{}, false
	}
	return image.Pt(w, h), true
}

// openRemote opens a PipeWire connection to the screencast; the caller
// passes it to a child process and closes its own copy.
func (b *portalBackend) openRemote(ctx context.Context) (*os.File, error) {
	var fd dbus.UnixFD
	if err := portal.Object(b.conn).CallWithContext(ctx, screenCastIface+".OpenPipeWireRemote", 0,
		b.session, map[string]dbus.Variant{}).Store(&fd); err != nil {
		return nil, fmt.Errorf("open PipeWire stream: %w", err)
	}
	return os.NewFile(uintptr(fd), "pipewire"), nil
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
	remote, err := b.openRemote(ctx)
	if err != nil {
		return nil, err
	}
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

func (b *portalBackend) pixelsPerUnit() float64 { return b.pxPerUnit }
