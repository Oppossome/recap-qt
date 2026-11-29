package record

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func seconds(d time.Duration) string { return strconv.FormatFloat(d.Seconds(), 'f', 6, 64) }

// Trim writes the part of src between in and out to dst. It re-encodes so
// cuts are frame-accurate rather than snapped to keyframes.
func Trim(ctx context.Context, src, dst string, in, out time.Duration) error {
	if out <= in {
		return fmt.Errorf("trim: empty range %v-%v", in, out)
	}
	return runFFmpeg(ctx, "-ss", seconds(in), "-to", seconds(out), "-i", src,
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "20", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart", "-y", dst)
}

// ProbeFrames returns the number of video frames in path. It reads the
// container's frame count, and counts packets when that is missing.
func ProbeFrames(ctx context.Context, path string) (int, error) {
	if n, err := probeStreamInt(ctx, path, "nb_frames"); err == nil && n > 0 {
		return n, nil
	}
	n, err := probeStreamInt(ctx, path, "nb_read_packets", "-count_packets")
	if err != nil {
		return 0, err
	}
	if n <= 0 {
		return 0, fmt.Errorf("probe frames %s: no video frames", filepath.Base(path))
	}
	return n, nil
}

// probeStreamInt reads one integer entry of the first video stream.
func probeStreamInt(ctx context.Context, path, entry string, extra ...string) (int, error) {
	args := append([]string{"-v", "error", "-select_streams", "v:0"}, extra...)
	args = append(args, "-show_entries", "stream="+entry, "-of", "default=noprint_wrappers=1:nokey=1", path)
	out, err := exec.CommandContext(ctx, "ffprobe", args...).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe %s %s: %w", entry, filepath.Base(path), err)
	}
	n, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil {
		return 0, fmt.Errorf("ffprobe %s %s: unexpected value %q", entry, filepath.Base(path), out)
	}
	return n, nil
}

// DecodeFrame returns the first frame at or after offset at, scaled to
// size. Pass a time half a frame before the wanted frame so timestamp
// rounding can't pick a neighbour.
func DecodeFrame(ctx context.Context, path string, at time.Duration, size image.Point) (*image.RGBA, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-nostdin",
		"-ss", seconds(at), "-i", path, "-an", "-frames:v", "1",
		"-vf", fmt.Sprintf("scale=%d:%d", size.X, size.Y),
		"-f", "rawvideo", "-pix_fmt", "rgba", "-")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("decode frame at %v: %w: %s", at, err, strings.TrimSpace(stderr.String()))
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	if stdout.Len() != len(img.Pix) {
		return nil, fmt.Errorf("decode frame at %v: got %d bytes, want %d", at, stdout.Len(), len(img.Pix))
	}
	copy(img.Pix, stdout.Bytes())
	return img, nil
}

// Filmstrip returns n frames spread evenly over the video, each scaled to
// height pixels tall, decoded from a single ffmpeg run.
func Filmstrip(ctx context.Context, path string, duration time.Duration, n, height int) ([]image.Image, error) {
	if n <= 0 || duration <= 0 {
		return nil, errors.New("filmstrip: nothing to extract")
	}
	rate := float64(n) / duration.Seconds()
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-nostdin", "-i", path,
		"-vf", fmt.Sprintf("fps=%f,scale=-2:%d", rate, height), "-frames:v", strconv.Itoa(n),
		"-f", "image2pipe", "-vcodec", "png", "-")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("filmstrip: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("filmstrip: start ffmpeg: %w", err)
	}
	r := bufio.NewReader(stdout)
	var frames []image.Image
	for len(frames) < n {
		img, err := png.Decode(r)
		if err != nil {
			break // end of stream
		}
		frames = append(frames, img)
	}
	_, _ = io.Copy(io.Discard, r)
	if err := cmd.Wait(); err != nil && len(frames) == 0 {
		return nil, fmt.Errorf("filmstrip: %w", err)
	}
	if len(frames) == 0 {
		return nil, errors.New("filmstrip: no frames decoded")
	}
	return frames, nil
}

// Stream decodes a video's frames as RGBA images for playback.
type Stream struct {
	cmd    *exec.Cmd
	r      *bufio.Reader
	size   image.Point
	cancel context.CancelFunc
}

// OpenStream decodes path at its native frame rate, starting with the first
// frame at or after offset from, scaled to size.
func OpenStream(ctx context.Context, path string, from time.Duration, size image.Point) (*Stream, error) {
	ctx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-nostdin",
		"-ss", seconds(from), "-i", path, "-an",
		"-vf", fmt.Sprintf("scale=%d:%d", size.X, size.Y),
		"-f", "rawvideo", "-pix_fmt", "rgba", "-")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, fmt.Errorf("decode: %w", err)
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, fmt.Errorf("decode: start ffmpeg: %w", err)
	}
	return &Stream{cmd: cmd, r: bufio.NewReaderSize(stdout, size.X*size.Y*4), size: size, cancel: cancel}, nil
}

// Next returns the next frame, or io.EOF at the end of the video.
func (s *Stream) Next() (*image.RGBA, error) {
	img := image.NewRGBA(image.Rectangle{Max: s.size})
	if _, err := io.ReadFull(s.r, img.Pix); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, io.EOF
		}
		return nil, err //nolint:wrapcheck // io.EOF must stay recognisable
	}
	return img, nil
}

// Close stops decoding.
func (s *Stream) Close() {
	s.cancel()
	_ = s.cmd.Wait()
}
