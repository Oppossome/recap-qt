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

	"github.com/Oppossome/recap-qt/internal/config"
	"github.com/Oppossome/recap-qt/internal/gui/overlay"
	"github.com/Oppossome/recap-qt/internal/gui/quickaccess"
	"github.com/Oppossome/recap-qt/internal/gui/recordhud"
	"github.com/Oppossome/recap-qt/internal/gui/trim"
	"github.com/Oppossome/recap-qt/internal/history"
	"github.com/Oppossome/recap-qt/internal/platform/clipboard"
	"github.com/Oppossome/recap-qt/internal/platform/record"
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
	// OnPopup, if set, is called when the Quick Access popup is about to
	// show (see CaptureAreaOptions.OnPopup).
	OnPopup func()
	// History, if set, remembers the recording.
	History *history.Store
}

// Record records every screen (FullScreen) or opens the capture screen in
// Record mode, then records with the recording bar and saves, copies and
// shows the recording as the after-capture settings say. It returns the
// saved path, if any. It must run inside ui.Run.
func Record(ctx context.Context, opts RecordOptions) (string, error) {
	cfg := opts.Config
	if !opts.FullScreen {
		res, err := Interactive(ctx, InteractiveOptions{
			CaptureAreaOptions: CaptureAreaOptions{Config: cfg, NoSave: opts.NoSave, OnPopup: opts.OnPopup, History: opts.History},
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
		cfg:     cfg,
		frozen:  frozen,
		region:  frozen.image.Rect,
		audio:   record.Audio{System: audio.System, Mic: audio.Mic},
		stop:    opts.Stop,
		noSave:  opts.NoSave,
		onPopup: opts.OnPopup,
		history: opts.History,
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
	// onPopup is called when the Quick Access popup is about to show.
	onPopup func()
	// history, if set, remembers the recording.
	history *history.Store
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
	dir, err := os.MkdirTemp("", "recap-qt-rec-")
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
	return finishRecording(ctx, cfg, mp4, req)
}

// finishRecording converts (to GIF if configured), saves, copies and shows
// the recording, handling Trim… and Convert to GIF from the popup.
// req.onPopup, if set, is called when the popup is about to show; req.history,
// if set, remembers the recording.
func finishRecording(ctx context.Context, cfg config.Config, mp4 string, req recordRequest) (string, error) {
	format := cfg.Recording.Format
	file, err := outputFile(ctx, format, mp4)
	if err != nil {
		return "", err
	}
	saveFile := fileSaver(cfg)
	save, copyFile, popup := commitPlan(cfg.AfterCapture, req.noSave)

	var saved string
	if save {
		if saved, err = saveFile(file); err != nil {
			return "", err
		}
	}
	copied := false
	copyRecording := func(ctx context.Context, path string) error {
		// The clipboard holds a path, so it must outlive this function's
		// temporary folder.
		durable, err := durableCopy(path, saved)
		if err != nil {
			return err
		}
		if err := clipboard.WriteFile(ctx, durable); err != nil {
			return err
		}
		copied = true
		return nil
	}
	if copyFile {
		if err := copyRecording(ctx, file); err != nil {
			return saved, fmt.Errorf("copy recording: %w", err)
		}
	}
	// The popup and History both show the first frame and the length.
	var (
		thumb *image.RGBA
		dur   time.Duration
	)
	if popup || req.history != nil {
		if thumb, dur, err = videoInfo(ctx, mp4); err != nil {
			if popup {
				return saved, err
			}
			slog.Warn("could not add the recording to History", "err", err)
		}
	}
	var ref *historyRef
	if thumb != nil {
		ref = rememberVideo(req.history, file, masterOf(file, mp4), thumb, dur, saved, copied)
	}
	if !popup {
		return saved, nil
	}
	slot := beginPopup(req.onPopup)
	defer slot.Release()

	for trims := 0; ; trims++ {
		outcome, err := quickaccess.Show(ctx,
			quickaccess.Item{Image: thumb, SavedPath: saved, Copied: copied, Video: &quickaccess.Video{Path: file, Duration: dur}},
			quickaccess.Options{Slot: slot, Timeout: cfg.PopupTimeout.Duration},
			quickaccess.Actions{
				CopyFile: func(ctx context.Context, path string) error {
					if err := copyRecording(ctx, path); err != nil {
						return err
					}
					ref.setCopied(true)
					return nil
				},
				SaveFile: func(path string) (string, error) {
					p, err := saveFile(path)
					if err == nil {
						saved = p
						ref.saved(p)
					}
					return p, err
				},
				Reveal:   revealFile,
				DragFile: func() (string, error) { return dragCopy(file) },
				ConvertGIF: func(ctx context.Context) (quickaccess.Converted, error) {
					gif, gifSaved, err := convertRecording(ctx, mp4, saved)
					if err != nil {
						return quickaccess.Converted{}, err
					}
					// Trim… now trims the MP4 and converts again.
					format, file, saved, copied = config.RecordGIF, gif, gifSaved, false
					ref.replaceVideo(file, mp4, thumb, dur)
					ref.saved(saved)
					ref.setCopied(false) // the clipboard holds the MP4
					return quickaccess.Converted{Path: gif, SavedPath: gifSaved}, nil
				},
				CanTrim: true,
			})
		if err != nil || outcome != quickaccess.Trim {
			return saved, err
		}
		trimmed, ok, err := trimRecording(ctx, cfg, mp4, filepath.Dir(mp4), thumb.Rect.Size(), trims)
		if err != nil {
			return saved, err
		}
		if !ok {
			continue // trim cancelled: back to the popup
		}
		mp4 = trimmed
		copied = false // the clipboard holds the untrimmed recording
		if file, err = outputFile(ctx, format, mp4); err != nil {
			return saved, err
		}
		if saved != "" {
			if err := replaceFile(file, saved); err != nil {
				return saved, fmt.Errorf("update saved recording: %w", err)
			}
		}
		if thumb, dur, err = videoInfo(ctx, mp4); err != nil {
			return saved, err
		}
		ref.replaceVideo(file, masterOf(file, mp4), thumb, dur)
		ref.setCopied(false)
	}
}

// videoInfo is a recording's first frame and length.
func videoInfo(ctx context.Context, video string) (*image.RGBA, time.Duration, error) {
	thumb, err := thumbnail(ctx, video)
	if err != nil {
		return nil, 0, err
	}
	dur, err := record.Duration(ctx, video)
	if err != nil {
		return nil, 0, err
	}
	return thumb, dur, nil
}

// outputFile is the file the user gets for the master MP4 in format: the
// MP4 itself, or a GIF converted from it.
func outputFile(ctx context.Context, format config.RecordFormat, mp4 string) (string, error) {
	if format != config.RecordGIF {
		return mp4, nil
	}
	gif := strings.TrimSuffix(mp4, filepath.Ext(mp4)) + ".gif"
	if err := record.ToGIF(ctx, mp4, gif); err != nil {
		return "", fmt.Errorf("convert to GIF: %w", err)
	}
	return gif, nil
}

// convertRecording converts the master MP4 to a GIF for Convert to GIF.
// When the recording was saved, the GIF is saved next to it under the
// same name, and the saved MP4 is kept. It returns the GIF and the saved
// GIF, if any.
func convertRecording(ctx context.Context, mp4, saved string) (gif, gifSaved string, err error) {
	if gif, err = outputFile(ctx, config.RecordGIF, mp4); err != nil {
		return "", "", err
	}
	if saved == "" {
		return gif, "", nil
	}
	if gifSaved, err = saveGIFBeside(gif, saved); err != nil {
		return "", "", err
	}
	return gif, gifSaved, nil
}

// saveGIFBeside copies gif next to the saved recording, under its name
// with a .gif extension, and returns that path. The saved file stays.
func saveGIFBeside(gif, saved string) (string, error) {
	gifSaved := strings.TrimSuffix(saved, filepath.Ext(saved)) + ".gif"
	if err := copyFileTo(gif, gifSaved); err != nil {
		return "", fmt.Errorf("save GIF: %w", err)
	}
	return gifSaved, nil
}

// trimRecording opens the trim window for mp4 and writes the kept range
// to a new file in dir. ok is false if the user cancelled.
func trimRecording(ctx context.Context, cfg config.Config, mp4, dir string, size image.Point, n int) (string, bool, error) {
	frames, err := record.ProbeFrames(ctx, mp4)
	if err != nil {
		return "", false, fmt.Errorf("trim: %w", err)
	}
	r, ok, err := trim.Show(ctx, trim.Options{Path: mp4, Frames: frames, Size: size, FPS: cfg.Recording.FPS})
	if err != nil || !ok {
		return "", false, err
	}
	out := filepath.Join(dir, fmt.Sprintf("trimmed-%d.mp4", n))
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
	dir, err := cacheDir("recordings")
	if err != nil {
		return "", err
	}
	dst := filepath.Join(dir, recordingName(time.Now(), filepath.Ext(path)))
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
	return "recap-qt_" + now.Format("2006-01-02_15-04-05") + ext
}
