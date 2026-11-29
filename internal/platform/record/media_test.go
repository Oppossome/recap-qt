package record

import (
	"context"
	"errors"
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
	st, err := OpenStream(context.Background(), src, 3*time.Second, image.Pt(160, 120), 30)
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
