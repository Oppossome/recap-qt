package quickaccess

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// result is the line under the card: what the last action did.
type result struct {
	text   string
	failed bool
	// retry repeats the failed action; nil offers no Retry.
	retry func()
}

// mainAction is the action that gets the accent: whichever of Copy and
// Save has not happened yet.
type mainAction int

const (
	mainNone mainAction = iota
	mainCopy
	mainSave
)

func primaryAction(copied, saved bool) mainAction {
	switch {
	case !copied:
		return mainCopy
	case !saved:
		return mainSave
	default:
		return mainNone
	}
}

// setResult shows text in the result line and resizes the popup when the
// line first appears.
func (p *popup) setResult(r result) {
	p.result = r
	p.resize()
	p.sync()
}

// run executes work off the main thread, one action at a time. On success
// done runs on the main thread to apply the outcome and returns the message
// to show; the timer then starts over. On failure the error stays in the
// result line, with Retry when retry is set, and the timer stops.
func (p *popup) run(what string, retry func(), work func() (done func() string, err error)) {
	if p.busy {
		return
	}
	p.busy = true
	p.sync()
	p.tasks.Add(1)
	go func() {
		defer p.tasks.Done()
		done, err := work()
		ui.Post(func() {
			p.busy = false
			if p.closed() {
				return
			}
			if err != nil {
				p.fail(what, err, retry)
				return
			}
			p.restartTimer()
			p.setResult(result{text: done()})
		})
	}()
}

// fail logs err and keeps it in the result line, with Retry when retry
// is set.
func (p *popup) fail(what string, err error, retry func()) {
	slog.Error("quick access action failed", "action", what, "err", err)
	p.setResult(result{text: fmt.Sprintf("Could not %s: %v", what, err), failed: true, retry: retry})
}

func (p *popup) copy() {
	video, img := p.item.Video, p.item.Image
	p.run("copy", p.copy, func() (func() string, error) {
		var err error
		msg := "Copied to clipboard"
		if video != nil {
			err, msg = p.actions.CopyFile(p.ctx, video.Path), "Copied "+filepath.Base(video.Path)
		} else {
			err = p.actions.Copy(p.ctx, img)
		}
		if err != nil {
			return nil, err
		}
		return func() string { p.copied = true; return msg }, nil
	})
}

// saveOrReveal saves an unsaved capture, or shows a saved one in its
// folder.
func (p *popup) saveOrReveal() {
	if p.savedPath != "" {
		p.reveal()
		return
	}
	p.save()
}

func (p *popup) save() {
	video, img := p.item.Video, p.item.Image
	p.run("save", p.save, func() (func() string, error) {
		var (
			path string
			err  error
		)
		if video != nil {
			path, err = p.actions.SaveFile(video.Path)
		} else {
			path, err = p.actions.Save(img)
		}
		if err != nil {
			return nil, err
		}
		return func() string {
			p.savedPath = path
			return "Saved " + filepath.Base(path)
		}, nil
	})
}

func (p *popup) reveal() {
	if p.savedPath == "" || p.actions.Reveal == nil {
		return
	}
	path := p.savedPath
	p.run("show the file", p.reveal, func() (func() string, error) {
		if err := p.actions.Reveal(path); err != nil {
			return nil, err
		}
		return func() string { return "Shown in " + filepath.Base(filepath.Dir(path)) }, nil
	})
}

// canConvert reports whether Convert to GIF applies: an MP4 recording
// with a converter.
func canConvert(item Item, a Actions) bool {
	return item.Video != nil && a.ConvertGIF != nil && filepath.Ext(item.Video.Path) != ".gif"
}

// convert turns the recording into a GIF in place: the popup now shows,
// copies, saves and drags the GIF. The clipboard still holds the MP4, so
// Copied clears.
func (p *popup) convert() {
	if p.busy || !canConvert(p.item, p.actions) {
		return
	}
	p.setResult(result{text: "Converting to GIF…"})
	p.run("convert to GIF", p.convert, func() (func() string, error) {
		c, err := p.actions.ConvertGIF(p.ctx)
		if err != nil {
			return nil, err
		}
		size := fileSize(c.Path)
		return func() string {
			v := *p.item.Video
			v.Path = c.Path
			p.item.Video = &v
			p.savedPath = c.SavedPath
			p.copied = false
			p.dragPath = ""
			if c.SavedPath != "" {
				return "Saved " + filepath.Base(c.SavedPath) + size
			}
			return "Converted to GIF" + size
		}, nil
	})
}

// fileSize formats the size of path as " · 2.4 MB", or nothing if it
// cannot be read.
func fileSize(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return " · " + formatBytes(info.Size())
}

func formatBytes(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// errNoDragFile means the capture cannot be dragged before it is saved.
var errNoDragFile = errors.New("save it first")
