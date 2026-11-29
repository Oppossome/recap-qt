package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/gui/overlay"
	"github.com/Oppossome/goshot/internal/gui/quickaccess"
	"github.com/Oppossome/goshot/internal/gui/recordhud"
	"github.com/Oppossome/goshot/internal/gui/trim"
	"github.com/Oppossome/goshot/internal/platform/clipboard"
	"github.com/Oppossome/goshot/internal/platform/record"
)

// RecordOptions configures a screen recording.
type RecordOptions struct {
	Config config.Config
	// FullScreen records every screen instead of a selected area.
	FullScreen bool
	// NoSave overrides saving (the --no-save flag).
	NoSave bool
	// Stop delivers stop requests from outside the recording bar.
	Stop <-chan struct{}
}

// Record records every screen (FullScreen) or opens the capture screen in
// Record mode, then records with the recording bar and saves, copies and
// shows the recording as the after-capture settings say. It returns the
// saved path, if any. It must run inside ui.Run.
func Record(ctx context.Context, opts RecordOptions) (string, error) {
	cfg := opts.Config
	if !opts.FullScreen {
		res, err := Interactive(ctx, InteractiveOptions{
			CaptureAreaOptions: CaptureAreaOptions{Config: cfg, NoSave: opts.NoSave},
			Mode:               overlay.ModeRecord,
			BeginRecording:     func() (<-chan struct{}, func()) { return opts.Stop, func() {} },
		})
		return res.Path, err
	}
	frozen, err := grab(ctx, cfg.Backend, false)
	if err != nil {
		return "", err
	}
	stop := startPopupPlacement()
	defer stop()
	audio := configAudio(cfg)
	return recordRegion(ctx, recordRequest{
		cfg:    cfg,
		frozen: frozen,
		region: frozen.image.Rect,
		audio:  record.Audio{System: audio.System, Mic: audio.Mic},
		stop:   opts.Stop,
		noSave: opts.NoSave,
	})
}

// recordRequest is a recording of a region of a frozen screen.
type recordRequest struct {
	cfg    config.Config
	frozen frozenScreen
	region image.Rectangle // image pixels of frozen
	audio  record.Audio
	stop   <-chan struct{} // stop requests from outside the recording bar
	noSave bool
}

// recordRegion records req.region with the recording bar, then finishes the
// recording. It returns the saved path, if any.
func recordRegion(ctx context.Context, req recordRequest) (string, error) {
	cfg := req.cfg
	global, ok := record.EvenRect(req.region.Add(req.frozen.origin))
	if !ok {
		return "", errors.New("the selected area is too small to record")
	}
	screen := req.frozen.image.Rect.Add(req.frozen.origin)

	settings := record.Settings{Region: global, FPS: cfg.Recording.FPS, Cursor: cfg.Recording.Cursor, Audio: req.audio}
	backend, err := record.Open(ctx, settings, screen)
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "goshot-rec-")
	if err != nil {
		_ = backend.Close()
		return "", fmt.Errorf("create recording folder: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctrl := record.New(backend, record.Options{Dir: dir, Join: record.Join})
	defer func() {
		if err := ctrl.Close(); err != nil {
			slog.Warn("close recorder", "err", err)
		}
	}()

	mp4, err := recordhud.Run(ctx, ctrl, recordhud.Options{
		Countdown:     cfg.Recording.Countdown.Duration,
		Stop:          req.stop,
		Area:          global,
		Screen:        screen,
		PixelsPerUnit: record.PixelsPerUnit(backend),
	})
	if errors.Is(err, recordhud.ErrCancelled) {
		return "", ErrCancelled
	}
	if err != nil {
		return "", err
	}
	return finishRecording(ctx, cfg, mp4, req.noSave)
}

// finishRecording converts (to GIF if configured), saves, copies and shows
// the recording, handling Trim… from the popup.
func finishRecording(ctx context.Context, cfg config.Config, mp4 string, noSave bool) (string, error) {
	file, err := outputFile(ctx, cfg, mp4)
	if err != nil {
		return "", err
	}
	saveFile := fileSaver(cfg)
	save, copyFile, popup := commitPlan(cfg.AfterCapture, noSave)

	var saved string
	if save {
		if saved, err = saveFile(file); err != nil {
			return "", err
		}
	}
	copyRecording := func(ctx context.Context, path string) error {
		// The clipboard holds a path, so it must outlive this function's
		// temporary folder.
		durable, err := durableCopy(path, saved)
		if err != nil {
			return err
		}
		return clipboard.WriteFile(ctx, durable)
	}
	if copyFile {
		if err := copyRecording(ctx, file); err != nil {
			return saved, fmt.Errorf("copy recording: %w", err)
		}
	}
	if !popup {
		return saved, nil
	}

	for trims := 0; ; trims++ {
		thumb, err := thumbnail(ctx, mp4)
		if err != nil {
			return saved, err
		}
		dur, err := record.Duration(ctx, mp4)
		if err != nil {
			return saved, err
		}
		outcome, err := quickaccess.Show(ctx,
			quickaccess.Item{Image: thumb, SavedPath: saved, Video: &quickaccess.Video{Path: file, Duration: dur}},
			quickaccess.Options{Timeout: cfg.PopupTimeout.Duration},
			quickaccess.Actions{
				CopyFile: copyRecording,
				SaveFile: func(path string) (string, error) {
					p, err := saveFile(path)
					if err == nil {
						saved = p
					}
					return p, err
				},
				CanTrim: true,
			})
		if err != nil || outcome != quickaccess.Trim {
			return saved, err
		}
		trimmed, ok, err := trimRecording(ctx, cfg, mp4, thumb.Rect.Size(), trims)
		if err != nil {
			return saved, err
		}
		if !ok {
			continue // trim cancelled: back to the popup
		}
		mp4 = trimmed
		if file, err = outputFile(ctx, cfg, mp4); err != nil {
			return saved, err
		}
		if saved != "" {
			if err := replaceFile(file, saved); err != nil {
				return saved, fmt.Errorf("update saved recording: %w", err)
			}
		}
	}
}

// outputFile is the file the user gets for the master MP4: the MP4 itself,
// or a GIF converted from it.
func outputFile(ctx context.Context, cfg config.Config, mp4 string) (string, error) {
	if cfg.Recording.Format != config.RecordGIF {
		return mp4, nil
	}
	gif := strings.TrimSuffix(mp4, filepath.Ext(mp4)) + ".gif"
	if err := record.ToGIF(ctx, mp4, gif); err != nil {
		return "", fmt.Errorf("convert to GIF: %w", err)
	}
	return gif, nil
}

// trimRecording opens the trim window for mp4 and writes the kept range
// to a new file next to it. ok is false if the user cancelled.
func trimRecording(ctx context.Context, cfg config.Config, mp4 string, size image.Point, n int) (string, bool, error) {
	frames, err := record.ProbeFrames(ctx, mp4)
	if err != nil {
		return "", false, fmt.Errorf("trim: %w", err)
	}
	r, ok, err := trim.Show(ctx, trim.Options{Path: mp4, Frames: frames, Size: size, FPS: cfg.Recording.FPS})
	if err != nil || !ok {
		return "", false, err
	}
	out := filepath.Join(filepath.Dir(mp4), fmt.Sprintf("trimmed-%d.mp4", n))
	in, end := r.CutTimes()
	if err := record.Trim(ctx, mp4, out, in, end); err != nil {
		return "", false, err
	}
	return out, true, nil
}

// replaceFile atomically replaces dst with a copy of src: the copy is
// written next to dst and renamed over it, so a failure leaves dst intact.
func replaceFile(src, dst string) error {
	tmp := filepath.Join(filepath.Dir(dst), "."+filepath.Base(dst)+".tmp")
	_ = os.Remove(tmp)
	if err := copyFileTo(src, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("replace %s: %w", dst, err)
	}
	return nil
}

// thumbnail is the recording's first frame as RGBA.
func thumbnail(ctx context.Context, video string) (*image.RGBA, error) {
	frame, err := record.Frame(ctx, video, 0)
	if err != nil {
		return nil, err
	}
	b := frame.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(rgba, rgba.Rect, frame, b.Min, draw.Src)
	return rgba, nil
}

// fileSaver returns a function that copies a recording into the configured
// folder with a timestamped name and the file's extension.
func fileSaver(cfg config.Config) func(path string) (string, error) {
	return func(src string) (string, error) {
		dir, err := cfg.ResolvedSaveDir()
		if err != nil {
			return "", err
		}
		name := recordingName(time.Now(), filepath.Ext(src))
		dst := filepath.Join(dir, name)
		if err := copyFileTo(src, dst); err != nil {
			return "", err
		}
		return dst, nil
	}
}

// durableCopy returns a path to the recording that survives the temporary
// recording folder: the saved file if there is one, otherwise a copy in the
// user cache folder.
func durableCopy(path, saved string) (string, error) {
	if saved != "" {
		return saved, nil
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("find cache folder: %w", err)
	}
	dst := filepath.Join(cache, "goshot", "recordings", recordingName(time.Now(), filepath.Ext(path)))
	if err := copyFileTo(path, dst); err != nil && !errors.Is(err, os.ErrExist) {
		return "", err
	}
	return dst, nil
}

// copyFileTo copies src to a new file dst, creating parent folders. It
// refuses to overwrite.
func copyFileTo(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fmt.Errorf("create %s: %w", filepath.Dir(dst), err)
	}
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return fmt.Errorf("write %s: %w", dst, err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close %s: %w", dst, err)
	}
	return nil
}

// recordingName is a timestamped file name, matching screenshots.
func recordingName(now time.Time, ext string) string {
	return "goshot_" + now.Format("2006-01-02_15-04-05") + ext
}
