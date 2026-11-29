package record

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// testVideo makes a 4 second 320x240 clip with ffmpeg's test pattern.
func testVideo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	path := filepath.Join(t.TempDir(), "src.mp4")
	if err := runFFmpeg(context.Background(), "-f", "lavfi", "-i", "testsrc=duration=4:size=320x240:rate=30",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-y", path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestTrimIsFrameAccurate(t *testing.T) {
	ctx := context.Background()
	src := testVideo(t)
	dst := filepath.Join(t.TempDir(), "out.mp4")
	if err := Trim(ctx, src, dst, 1200*time.Millisecond, 2500*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	d, err := Duration(ctx, dst)
	if err != nil {
		t.Fatal(err)
	}
	if diff := d - 1300*time.Millisecond; diff < -40*time.Millisecond || diff > 40*time.Millisecond {
		t.Fatalf("trimmed duration %v, want ~1.3s", d)
	}
	if err := Trim(ctx, src, dst, 2*time.Second, time.Second); err == nil {
		t.Fatal("empty range: expected error")
	}
}

func TestFilmstrip(t *testing.T) {
	src := testVideo(t)
	frames, err := Filmstrip(context.Background(), src, 4*time.Second, 8, 48)
	if err != nil {
		t.Fatal(err)
	}
	if len(frames) != 8 || frames[0].Bounds().Dy() != 48 || frames[0].Bounds().Dx() != 64 {
		t.Fatalf("got %d frames of %v", len(frames), frames[0].Bounds())
	}
}

func TestStreamDecodesUntilEOF(t *testing.T) {
	src := testVideo(t)
	st, err := OpenStream(context.Background(), src, 3*time.Second, image.Pt(160, 120))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	n := 0
	for {
		img, err := st.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if img.Rect.Size() != image.Pt(160, 120) {
			t.Fatalf("frame size %v", img.Rect.Size())
		}
		n++
	}
	if n < 28 || n > 32 {
		t.Fatalf("decoded %d frames from the last second, want ~30", n)
	}
}

// hasAudio reports whether ffprobe finds an audio stream in path.
func hasAudio(t *testing.T, path string) bool {
	t.Helper()
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a", "-show_entries", "stream=codec_name",
		"-of", "csv=p=0", path).Output()
	if err != nil {
		t.Fatalf("ffprobe: %v", err)
	}
	return len(out) > 0
}

func TestTrimAndJoinKeepAudio(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	ctx := context.Background()
	dir := t.TempDir()
	// A segment like the recorders write: H.264 plus Opus in Matroska.
	seg := filepath.Join(dir, "seg.mkv")
	if err := runFFmpeg(ctx, "-f", "lavfi", "-i", "testsrc=duration=3:size=320x240:rate=30",
		"-f", "lavfi", "-i", "sine=duration=3", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "libopus", "-y", seg); err != nil {
		t.Skipf("ffmpeg cannot make an Opus test clip: %v", err)
	}
	joined := filepath.Join(dir, "joined.mp4")
	if err := Join(ctx, []Piece{{Path: seg}, {Path: seg}}, joined); err != nil {
		t.Fatal(err)
	}
	if !hasAudio(t, joined) {
		t.Fatal("Join dropped the audio")
	}
	trimmed := filepath.Join(dir, "trimmed.mp4")
	if err := Trim(ctx, joined, trimmed, time.Second, 4*time.Second); err != nil {
		t.Fatal(err)
	}
	if !hasAudio(t, trimmed) {
		t.Fatal("Trim dropped the audio")
	}
}

// halfFrameBefore is half a frame before frame i of a 30 fps clip starts,
// which is where the trim window seeks to land exactly on frame i.
func halfFrameBefore(i int) time.Duration {
	return max(0, time.Duration(2*i-1)*time.Second/60)
}

// frameByIndex decodes frame n of path by counting frames, not by time.
func frameByIndex(t *testing.T, path string, n int, size image.Point) *image.RGBA {
	t.Helper()
	out, err := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-nostdin", "-i", path, "-an",
		"-vf", fmt.Sprintf(`select=eq(n\,%d),scale=%d:%d`, n, size.X, size.Y), "-fps_mode", "passthrough",
		"-frames:v", "1", "-f", "rawvideo", "-pix_fmt", "rgba", "-").Output()
	if err != nil {
		t.Fatalf("decode frame %d: %v", n, err)
	}
	img := image.NewRGBA(image.Rectangle{Max: size})
	if len(out) != len(img.Pix) {
		t.Fatalf("frame %d: got %d bytes", n, len(out))
	}
	copy(img.Pix, out)
	return img
}

// pixelDiff is the mean absolute difference between two same-size images.
func pixelDiff(a, b *image.RGBA) float64 {
	sum := 0
	for i := range a.Pix {
		d := int(a.Pix[i]) - int(b.Pix[i])
		sum += max(d, -d)
	}
	return float64(sum) / float64(len(a.Pix))
}

// closestFrame is which of src's frames want-1..want+1 img looks most like.
func closestFrame(t *testing.T, src string, img *image.RGBA, want int) int {
	t.Helper()
	best, bestDiff := -1, 0.0
	for n := max(0, want-1); n <= want+1; n++ {
		if d := pixelDiff(img, frameByIndex(t, src, n, img.Rect.Size())); best < 0 || d < bestDiff {
			best, bestDiff = n, d
		}
	}
	return best
}

func TestProbeFrames(t *testing.T) {
	n, err := ProbeFrames(context.Background(), testVideo(t))
	if err != nil {
		t.Fatal(err)
	}
	if n != 120 {
		t.Fatalf("ProbeFrames = %d, want 120", n)
	}
}

func TestDecodeFrameIsExact(t *testing.T) {
	src := testVideo(t)
	size := image.Pt(160, 120)
	for _, n := range []int{0, 1, 2, 29, 30, 119} {
		got, err := DecodeFrame(context.Background(), src, halfFrameBefore(n), size)
		if err != nil {
			t.Fatalf("frame %d: %v", n, err)
		}
		if d := pixelDiff(got, frameByIndex(t, src, n, size)); d != 0 {
			t.Errorf("frame %d: differs from the frame decoded by index (diff %.2f)", n, d)
		}
	}
}

func TestStreamStartsOnTheSeekFrame(t *testing.T) {
	src := testVideo(t)
	size := image.Pt(160, 120)
	st, err := OpenStream(context.Background(), src, halfFrameBefore(29), size)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for n := 29; n <= 31; n++ {
		img, err := st.Next()
		if err != nil {
			t.Fatal(err)
		}
		if d := pixelDiff(img, frameByIndex(t, src, n, size)); d != 0 {
			t.Errorf("stream frame %d differs (diff %.2f)", n, d)
		}
	}
}

func TestTrimKeepsExactFrames(t *testing.T) {
	ctx := context.Background()
	src := testVideo(t)
	dst := filepath.Join(t.TempDir(), "out.mp4")
	// Keep frames 29..59, as the trim window's CutTimes does.
	if err := Trim(ctx, src, dst, halfFrameBefore(29), halfFrameBefore(60)); err != nil {
		t.Fatal(err)
	}
	n, err := ProbeFrames(ctx, dst)
	if err != nil {
		t.Fatal(err)
	}
	if n != 31 {
		t.Fatalf("trimmed clip has %d frames, want 31", n)
	}
	size := image.Pt(160, 120)
	if got := closestFrame(t, src, frameByIndex(t, dst, 0, size), 29); got != 29 {
		t.Errorf("first kept frame is source frame %d, want 29", got)
	}
	if got := closestFrame(t, src, frameByIndex(t, dst, 30, size), 59); got != 59 {
		t.Errorf("last kept frame is source frame %d, want 59", got)
	}
}
