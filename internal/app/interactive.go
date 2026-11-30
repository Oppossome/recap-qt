package app

import (
	"context"
	"image"
	"log/slog"

	"github.com/Oppossome/goshot/internal/config"
	"github.com/Oppossome/goshot/internal/gui/overlay"
	"github.com/Oppossome/goshot/internal/platform/record"
)

// InteractiveOptions configures the capture screen.
type InteractiveOptions struct {
	CaptureAreaOptions
	// Mode is selected when the screen opens; the user can change it.
	Mode overlay.Mode
	// BeginRecording, if set, is called when a recording starts. It returns
	// the channel that delivers stop requests from outside the recording
	// bar, and a function called when the recording ends.
	BeginRecording func() (stop <-chan struct{}, end func())
}

// InteractiveResult reports what the capture screen produced.
type InteractiveResult struct {
	Mode overlay.Mode
	Path string // the saved screenshot or recording, if any
	Text string // the recognised text (ModeText)
	Rect image.Rectangle
}

// Interactive freezes the screen and lets the user pick a mode (screenshot,
// text or recording, with its audio sources) and select an area or window.
// A screenshot is annotated in place and finished like CaptureArea; text is
// recognised and copied; a recording starts on the selected area. It must
// run inside ui.Run because it opens windows.
func Interactive(ctx context.Context, opts InteractiveOptions) (InteractiveResult, error) {
	cfg := opts.Config
	frozen, err := grab(ctx, cfg.Backend, true)
	if err != nil {
		return InteractiveResult{}, err
	}
	stop := startPopupPlacement()
	defer stop()

	capt, err := overlay.Capture(ctx, overlay.Input{
		Image:                frozen.image,
		Windows:              frozen.windowRects(),
		Mode:                 opts.Mode,
		Audio:                configAudio(cfg),
		SystemAudioAvailable: record.SystemAudioSupported(),
	})
	if err != nil {
		return InteractiveResult{}, err
	}
	res := InteractiveResult{Mode: capt.Mode, Rect: capt.Rect}
	switch capt.Mode {
	case overlay.ModeText:
		res.Text, err = copyText(ctx, cfg, frozen.image.SubImage(capt.Rect))
	case overlay.ModeRecord:
		rememberAudio(ctx, opts.ConfigPath, cfg, capt.Audio)
		res.Path, err = opts.record(ctx, frozen, capt)
	default:
		res.Path, err = finishScreenshot(ctx, opts.CaptureAreaOptions, frozen, capt)
	}
	return res, err
}

// finishScreenshot beautifies (if configured) and finishes an annotated
// capture.
func finishScreenshot(ctx context.Context, opts CaptureAreaOptions, frozen frozenScreen, capt overlay.Result) (string, error) {
	img := capt.Image
	var src *editSource
	if capt.Base != nil {
		src = &editSource{base: capt.Base, shapes: capt.Shapes}
	}
	if capt.Action != overlay.PinOnly && opts.Config.AfterCapture.Beautify {
		var err error
		if img, err = autoBeautify(img, opts.Config); err != nil {
			return "", err
		}
		// The framed image no longer matches the annotations' base.
		src = nil
	}
	return finishCapture(ctx, opts, img, src, frozen.origin.Add(capt.Rect.Min), capt.Action)
}

func (o InteractiveOptions) record(ctx context.Context, frozen frozenScreen, capt overlay.Result) (string, error) {
	var stop <-chan struct{}
	if o.BeginRecording != nil {
		var end func()
		stop, end = o.BeginRecording()
		defer end()
	}
	return recordRegion(ctx, recordRequest{
		cfg:     o.Config,
		frozen:  frozen,
		region:  capt.Rect,
		audio:   record.Audio{System: capt.Audio.System, Mic: capt.Audio.Mic},
		stop:    stop,
		noSave:  o.NoSave,
		onPopup: o.OnPopup,
	})
}

// configAudio is the recording audio choice stored in cfg.
func configAudio(cfg config.Config) overlay.AudioChoice {
	return overlay.AudioChoice{System: cfg.Recording.SystemAudio, Mic: cfg.Recording.Microphone}
}

// rememberAudio stores a changed audio choice in the config at path (when
// known), so the next recording starts with it. Failure is reported but
// does not stop the recording.
func rememberAudio(ctx context.Context, path string, cfg config.Config, audio overlay.AudioChoice) {
	if path == "" || configAudio(cfg) == audio {
		return
	}
	if err := storeAudio(path, audio); err != nil {
		slog.Warn("could not remember the audio choice", "err", err)
		notifyError(ctx, "Could not remember the recording audio choice", err)
	}
}

// storeAudio saves the audio choice, keeping everything else in the file
// as it is now.
func storeAudio(path string, audio overlay.AudioChoice) error {
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	cfg.Recording.SystemAudio, cfg.Recording.Microphone = audio.System, audio.Mic
	return config.Save(path, cfg)
}
