package record

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrMissingTool means an external program recording needs is not
// installed.
var ErrMissingTool = errors.New("required program not found")

// RequireTools checks that every named program is on PATH.
func RequireTools(names ...string) error {
	var missing []string
	for _, n := range names {
		if _, err := exec.LookPath(n); err != nil {
			missing = append(missing, n)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: install %s to record the screen", ErrMissingTool, strings.Join(missing, " and "))
	}
	return nil
}

// Settings are recording parameters shared by all backends.
type Settings struct {
	Region image.Rectangle // global screen pixels, even-sized
	FPS    int
	Cursor bool
	Audio  Audio
}

// Audio selects the sound sources recorded with the video. Both sources
// are mixed into one track.
type Audio struct {
	// System records what the computer plays (Linux only; see
	// SystemAudioSupported).
	System bool
	// Mic records the default microphone.
	Mic bool
}

// Any reports whether any audio is recorded.
func (a Audio) Any() bool { return a.System || a.Mic }

// PulseAudio/PipeWire source names for the default output monitor and the
// default microphone.
const (
	pulseMonitor = "@DEFAULT_MONITOR@"
	pulseMic     = "default"
)

// encodeArgs are the ffmpeg output arguments for segments. Every segment
// uses identical settings so they can be joined without re-encoding the
// video. audioInputs is how many audio inputs follow the video input.
func encodeArgs(audioInputs int, path string) []string {
	var args []string
	switch audioInputs {
	case 0:
	case 1:
		args = []string{"-map", "0:v", "-map", "1:a"}
	default:
		var in strings.Builder
		for i := 1; i <= audioInputs; i++ {
			fmt.Fprintf(&in, "[%d:a]", i)
		}
		args = []string{
			"-filter_complex", fmt.Sprintf("%samix=inputs=%d:duration=longest[a]", in.String(), audioInputs),
			"-map", "0:v", "-map", "[a]",
		}
	}
	if audioInputs > 0 {
		args = append(args, "-c:a", "aac", "-b:a", "160k")
	}
	return append(args, "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-pix_fmt", "yuv420p", "-y", path)
}

// pulseInputs are the ffmpeg inputs for the selected PulseAudio sources.
func pulseInputs(a Audio) [][]string {
	var inputs [][]string
	if a.System {
		inputs = append(inputs, []string{"-thread_queue_size", "1024", "-f", "pulse", "-i", pulseMonitor})
	}
	if a.Mic {
		inputs = append(inputs, []string{"-thread_queue_size", "1024", "-f", "pulse", "-i", pulseMic})
	}
	return inputs
}

// withAudio appends the audio inputs and the output arguments to the video
// input args.
func withAudio(args []string, audioInputs [][]string, path string) []string {
	for _, in := range audioInputs {
		args = append(args, in...)
	}
	return append(args, encodeArgs(len(audioInputs), path)...)
}

func boolFlag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// x11Args records region of X display (e.g. ":0") with the selected
// PulseAudio sources.
func x11Args(display string, s Settings, path string) []string {
	r := s.Region
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostats",
		"-thread_queue_size", "1024",
		"-f", "x11grab", "-framerate", strconv.Itoa(s.FPS), "-draw_mouse", boolFlag(s.Cursor),
		"-video_size", fmt.Sprintf("%dx%d", r.Dx(), r.Dy()),
		"-i", fmt.Sprintf("%s+%d,%d", display, r.Min.X, r.Min.Y),
	}
	return withAudio(args, pulseInputs(s.Audio), path)
}

// gdiArgs records region of the Windows desktop, plus the DirectShow
// microphone mic when it is not empty.
func gdiArgs(s Settings, mic, path string) []string {
	r := s.Region
	args := []string{
		"-hide_banner", "-loglevel", "error", "-nostats",
		"-thread_queue_size", "1024",
		"-f", "gdigrab", "-framerate", strconv.Itoa(s.FPS), "-draw_mouse", boolFlag(s.Cursor),
		"-offset_x", strconv.Itoa(r.Min.X), "-offset_y", strconv.Itoa(r.Min.Y),
		"-video_size", fmt.Sprintf("%dx%d", r.Dx(), r.Dy()),
		"-i", "desktop",
	}
	var audio [][]string
	if mic != "" {
		audio = append(audio, []string{"-thread_queue_size", "1024", "-f", "dshow", "-i", "audio=" + mic})
	}
	return withAudio(args, audio, path)
}

// parseDShowAudioDevices extracts the audio device names from the output
// of `ffmpeg -list_devices true -f dshow -i dummy`. It understands both
// the current format (`"Name" (audio)`) and the older one, where audio
// devices follow a "DirectShow audio devices" heading.
func parseDShowAudioDevices(out string) []string {
	var devices []string
	inAudio := false
	for line := range strings.Lines(out) {
		switch {
		case strings.Contains(line, "DirectShow audio devices"):
			inAudio = true
			continue
		case strings.Contains(line, "DirectShow video devices"):
			inAudio = false
			continue
		case strings.Contains(line, "Alternative name"):
			continue
		}
		start := strings.Index(line, `"`)
		end := strings.LastIndex(line, `"`)
		if start < 0 || end <= start {
			continue
		}
		rest := line[end+1:]
		if strings.Contains(rest, "(audio)") || (inAudio && strings.TrimSpace(rest) == "") {
			devices = append(devices, line[start+1:end])
		}
	}
	return devices
}

// processSegment is a recording subprocess. stop asks it to finish (q on
// ffmpeg's stdin, SIGINT for gst-launch -e).
type processSegment struct {
	cmd    *exec.Cmd
	stderr *os.File
	stop   func() error
	done   chan error
}

// startProcess launches cmd, capturing stderr for error messages.
func startProcess(cmd *exec.Cmd, stop func(*exec.Cmd) error) (*processSegment, error) {
	stderr, err := os.CreateTemp("", "recap-qt-rec-*.log")
	if err != nil {
		return nil, fmt.Errorf("create recorder log: %w", err)
	}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		_ = stderr.Close()
		_ = os.Remove(stderr.Name())
		return nil, fmt.Errorf("start %s: %w", filepath.Base(cmd.Path), err)
	}
	p := &processSegment{cmd: cmd, stderr: stderr, done: make(chan error, 1)}
	p.stop = func() error { return stop(cmd) }
	go func() { p.done <- cmd.Wait() }()
	// Fail fast if the recorder dies on startup (bad display, no device).
	select {
	case err := <-p.done:
		msg := p.log()
		p.cleanup()
		return nil, fmt.Errorf("%s exited immediately: %w: %s", filepath.Base(cmd.Path), err, msg)
	case <-time.After(300 * time.Millisecond):
	}
	return p, nil
}

// stopTimeout bounds how long a graceful stop may take (finishing the file).
const stopTimeout = 15 * time.Second

func (p *processSegment) Stop() error {
	defer p.cleanup()
	if err := p.stop(); err != nil {
		if killErr := p.cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			slog.Warn("kill recorder after failed stop", "err", killErr)
		}
		p.reap()
		return fmt.Errorf("ask recorder to stop: %w", err)
	}
	select {
	case err := <-p.done:
		if err != nil {
			return fmt.Errorf("recorder: %w: %s", err, p.log())
		}
		return nil
	case <-time.After(stopTimeout):
		_ = p.cmd.Process.Kill()
		p.reap()
		return fmt.Errorf("recorder did not finish within %v", stopTimeout)
	}
}

func (p *processSegment) Kill() {
	_ = p.cmd.Process.Kill()
	p.reap()
	p.cleanup()
}

// log returns the tail of the process's stderr.
func (p *processSegment) log() string {
	data, _ := os.ReadFile(p.stderr.Name())
	s := strings.TrimSpace(string(data))
	if len(s) > 500 {
		s = "…" + s[len(s)-500:]
	}
	return s
}

func (p *processSegment) cleanup() {
	_ = p.stderr.Close()
	_ = os.Remove(p.stderr.Name())
}

// startFFmpeg runs ffmpeg with args, stopping it by sending "q" on stdin,
// which makes it finish the file properly.
func startFFmpeg(ctx context.Context, args []string) (Segment, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg stdin: %w", err)
	}
	seg, err := startProcess(cmd, func(*exec.Cmd) error {
		_, err := io.WriteString(stdin, "q")
		_ = stdin.Close()
		return err // wrapped by Stop
	})
	if err != nil {
		return nil, err
	}
	return seg, nil
}

// runFFmpeg runs a short ffmpeg job and returns its error output on failure.
func runFFmpeg(ctx context.Context, args ...string) error {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-hide_banner", "-loglevel", "error", "-nostdin"}, args...)...)
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("ffmpeg: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// concatList is an ffmpeg concat demuxer script for pieces. Each piece is
// cut at its intended duration (outpoint), dropping the frames captured
// while the recorder was shutting down.
func concatList(pieces []Piece) string {
	var b strings.Builder
	b.WriteString("ffconcat version 1.0\n")
	for _, p := range pieces {
		// Inside single quotes, a quote is written as '\''.
		fmt.Fprintf(&b, "file '%s'\n", strings.ReplaceAll(p.Path, "'", `'\''`))
		if p.Duration > 0 {
			fmt.Fprintf(&b, "outpoint %.3f\n", p.Duration.Seconds())
		}
	}
	return b.String()
}

// Join combines pieces into an MP4 without re-encoding the video.
func Join(ctx context.Context, pieces []Piece, out string) error {
	if len(pieces) == 0 {
		return errors.New("nothing was recorded")
	}
	list := out + ".txt"
	if err := os.WriteFile(list, []byte(concatList(pieces)), 0o600); err != nil {
		return fmt.Errorf("write segment list: %w", err)
	}
	defer func() { _ = os.Remove(list) }()
	// Audio is re-encoded so Opus (Wayland) and AAC (ffmpeg) segments both
	// end up as AAC, which every MP4 player supports.
	return runFFmpeg(ctx, "-f", "concat", "-safe", "0", "-i", list, "-c:v", "copy", "-c:a", "aac", "-b:a", "160k", "-movflags", "+faststart", "-y", out)
}

// Duration returns a media file's length using ffprobe.
func Duration(ctx context.Context, path string) (time.Duration, error) {
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-show_entries", "format=duration",
		"-of", "default=noprint_wrappers=1:nokey=1", path).Output()
	if err != nil {
		return 0, fmt.Errorf("ffprobe %s: %w", filepath.Base(path), err)
	}
	secs, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	if err != nil {
		return 0, fmt.Errorf("ffprobe %s: unexpected duration %q", filepath.Base(path), out)
	}
	return time.Duration(secs * float64(time.Second)), nil
}

// Frame returns the video frame at offset as an image.
func Frame(ctx context.Context, path string, offset time.Duration) (image.Image, error) {
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, "ffmpeg", "-hide_banner", "-loglevel", "error", "-nostdin",
		"-ss", strconv.FormatFloat(offset.Seconds(), 'f', 3, 64), "-i", path,
		"-frames:v", "1", "-f", "image2pipe", "-vcodec", "png", "-")
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("extract frame: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	img, err := png.Decode(&stdout)
	if err != nil {
		return nil, fmt.Errorf("decode frame: %w", err)
	}
	return img, nil
}

// gifFilter builds the palette-based GIF filter: max width capped for
// file size, palette generated from the clip for good colours.
func gifFilter(fps, maxWidth int) string {
	return fmt.Sprintf("fps=%d,scale='min(%d,iw)':-2:flags=lanczos,split[a][b];[a]palettegen=stats_mode=diff[p];[b][p]paletteuse=dither=sierra2_4a",
		fps, maxWidth)
}

// ToGIF converts a video to an animated GIF.
func ToGIF(ctx context.Context, in, out string) error {
	return runFFmpeg(ctx, "-i", in, "-filter_complex", gifFilter(15, 960), "-loop", "0", "-y", out)
}

// reap waits for a process that was killed on purpose; its exit error is
// expected, so it is only logged for debugging.
func (p *processSegment) reap() {
	if err := <-p.done; err != nil {
		slog.Debug("recorder process ended", "err", err)
	}
}
