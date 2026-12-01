package history

import (
	"fmt"
	"image"
	"log/slog"
	"path/filepath"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
	hist "github.com/Oppossome/recap-qt/internal/history"
)

// run executes work off the main thread, one action at a time, and shows
// its message (or error) in the result line. then, when set, runs on the
// main thread after a success.
func (o *overlay) run(what string, work func() (string, error), then func()) {
	if o.acting {
		return
	}
	o.acting = true
	go func() {
		msg, err := work()
		o.win.Post(func() {
			o.acting = false
			if err != nil {
				o.fail(what, err)
				return
			}
			o.result.set(msg, false, false)
			if then != nil {
				then()
			}
		})
	}()
}

func (o *overlay) fail(what string, err error) {
	slog.Error("history action failed", "action", what, "err", err)
	o.result.set(fmt.Sprintf("Could not %s: %v", what, err), true, false)
}

// copy puts e on the clipboard; with andClose the overlay closes once it
// is there (Enter and double-click).
func (o *overlay) copy(e hist.Entry, andClose bool) {
	if e.Busy {
		return
	}
	o.menu.Close()
	var then func()
	if andClose {
		then = func() { o.finish(Result{}) }
	}
	o.run("copy", func() (string, error) {
		if err := o.actions.Copy(o.ctx, e); err != nil {
			return "", err
		}
		if e.Video() {
			return "Copied " + tileName(e), nil
		}
		return "Copied to clipboard", nil
	}, then)
}

// saveOrReveal saves an unsaved entry, or shows a saved one in its folder.
func (o *overlay) saveOrReveal(e hist.Entry) {
	if e.Busy {
		return
	}
	o.menu.Close()
	if e.Saved != "" {
		o.run("show the file", func() (string, error) {
			if err := o.actions.Reveal(e.Saved); err != nil {
				return "", err
			}
			return "Shown in " + folderName(e.Saved), nil
		}, nil)
		return
	}
	o.run("save", func() (string, error) {
		path, err := o.actions.Save(e)
		if err != nil {
			return "", err
		}
		return "Saved " + filepath.Base(path), nil
	}, nil)
}

// canConvert reports whether Convert to GIF applies to e.
func (o *overlay) canConvert(e hist.Entry) bool {
	return e.Video() && o.actions.ConvertGIF != nil && filepath.Ext(e.File) != ".gif"
}

// convert turns a recording into a GIF. It runs apart from the other
// actions and outlives the overlay; the store marks the entry busy.
func (o *overlay) convert(e hist.Entry) {
	if e.Busy || !o.canConvert(e) {
		return
	}
	o.result.set("Converting "+tileName(e)+" to GIF…", false, true)
	go func() {
		err := o.actions.ConvertGIF(o.ctx, e)
		o.win.Post(func() {
			if err != nil {
				o.fail("convert to GIF", err)
				return
			}
			msg := "Converted to GIF"
			if done, gerr := o.store.Get(e.ID); gerr == nil {
				msg += " · " + ui.FormatBytes(done.Size)
				if done.Saved != "" {
					msg = "Saved " + filepath.Base(done.Saved) + " · " + ui.FormatBytes(done.Size)
				}
			}
			o.result.set(msg, false, false)
		})
	}()
}

// forget removes e from History and selects its neighbour.
func (o *overlay) forget(e hist.Entry) {
	if e.Busy {
		return
	}
	o.menu.Close()
	i := o.selectedIndex()
	if next := moveSelection(i, len(o.entries), 1); next >= 0 && next != i {
		o.selected = o.entries[next].ID
	} else if prev := moveSelection(i, len(o.entries), -1); prev >= 0 {
		o.selected = o.entries[prev].ID
	}
	if err := o.store.Remove(e.ID); err != nil {
		o.fail("forget the capture", err)
		return
	}
	o.result.set("Forgot the capture from "+e.Created.Format("15:04"), false, false)
}

// leave closes the overlay so the app can open Edit… or Trim… on e.
func (o *overlay) leave(outcome Outcome, e hist.Entry) {
	if e.Busy {
		return
	}
	o.finish(Result{Outcome: outcome, Entry: e})
}

// askClear shows the confirmation strip for Clear history.
func (o *overlay) askClear() {
	n := len(o.store.List())
	if n == 0 {
		return
	}
	o.confirmText.SetText(fmt.Sprintf("Forget all <b>%d</b> captures? Saved files stay in the folder.", n))
	o.confirm.SetVisible(true)
	o.layout()
}

func (o *overlay) hideConfirm() {
	o.confirm.SetVisible(false)
	o.layout()
}

func (o *overlay) clearAll() {
	o.hideConfirm()
	if err := o.store.Clear(); err != nil {
		o.fail("clear History", err)
		return
	}
	o.result.set("Cleared History", false, false)
}

// menuItems lists what the ⋯ menu offers for e.
func (o *overlay) menuItems(e hist.Entry) []kit.MenuItem {
	var items []kit.MenuItem
	if e.Video() {
		items = append(items, kit.MenuItem{Icon: icons.ContentContentCut, Label: "Trim…", Keys: "Ctrl+T", Do: func() { o.leave(Trim, e) }})
		if o.canConvert(e) {
			items = append(items, kit.MenuItem{Icon: icons.ActionGIF, Label: "Convert to GIF", Keys: "Ctrl+G", Do: func() { o.convert(e) }})
		}
	} else {
		items = append(items, kit.MenuItem{Icon: icons.ImageEdit, Label: "Edit…", Keys: "Ctrl+E", Do: func() { o.leave(Edit, e) }})
	}
	return append(items,
		kit.MenuItem{Separator: true},
		kit.MenuItem{Icon: icons.ActionDelete, Label: "Forget", Keys: "Del", Danger: true, Do: func() { o.forget(e) }},
	)
}

// openMenu opens the ⋯ menu under the widget it belongs to.
func (o *overlay) openMenu(e hist.Entry, anchor *qt.QWidget) {
	o.openMenuAt(e, anchor, image.Rect(0, 0, anchor.Width(), anchor.Height()))
}

// openMenuAt opens the ⋯ menu at r, in from's coordinates.
func (o *overlay) openMenuAt(e hist.Entry, from *qt.QWidget, r image.Rectangle) {
	if e.Busy {
		return
	}
	at := from.MapTo2(o.win.QWidget, qt.NewQPoint2(r.Min.X, r.Min.Y))
	origin := image.Pt(at.X(), at.Y())
	o.menu.Open(o.menuItems(e), image.Rectangle{Min: origin, Max: origin.Add(r.Size())})
}

// handleKey runs the overlay's shortcuts. Every key is taken while the
// overlay is open, so none reach the filter or the buttons.
func (o *overlay) handleKey(k ui.Key) bool {
	if o.closing {
		return true
	}
	if o.menu.HandleKey(k) {
		return true
	}
	action := overlayKey(k)
	if action == keyClose {
		if o.confirm.IsVisible() {
			o.hideConfirm()
		} else {
			o.finish(Result{})
		}
		return true
	}
	if action == keyNone {
		return true
	}
	if move := map[keyAction]int{keyLeft: -1, keyRight: 1, keyUp: -columns, keyDown: columns}[action]; move != 0 {
		if i := moveSelection(o.selectedIndex(), len(o.entries), move); i >= 0 {
			o.selectID(o.entries[i].ID)
		}
		return true
	}
	e, ok := o.selectedEntry()
	if !ok {
		return true
	}
	switch action {
	case keyCopyClose:
		o.copy(e, true)
	case keyCopy:
		o.copy(e, false)
	case keySave:
		o.saveOrReveal(e)
	case keyEdit:
		if !e.Video() {
			o.leave(Edit, e)
		}
	case keyTrim:
		if e.Video() {
			o.leave(Trim, e)
		}
	case keyGIF:
		o.convert(e)
	case keyForget:
		o.forget(e)
	case keyMenu:
		if t := o.tileFor(e.ID); t != nil {
			t.sync()
			o.openMenu(e, t.moreBtn.QWidget)
		}
	}
	return true
}

// resultLine is the footer's account of the last action: a check, an
// error mark or a spinner, and a message.
type resultLine struct {
	*qt.QWidget
	icon   *qt.QWidget
	text   *qt.QLabel
	failed bool
	busy   bool
}

const resultIconDp = 14

func newResultLine() *resultLine {
	r := &resultLine{QWidget: qt.NewQWidget2()}
	row := qt.NewQHBoxLayout(r.QWidget)
	row.SetContentsMargins(0, 0, 0, 0)
	row.SetSpacing(6)
	r.icon = qt.NewQWidget2()
	r.icon.SetFixedSize2(resultIconDp, resultIconDp)
	r.icon.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		p := ui.NewPainter(r.icon)
		defer p.End()
		r.paintIcon(p)
	})
	r.text = qt.NewQLabel2()
	r.text.SetMinimumWidth(1)
	row.AddWidget(r.icon)
	row.AddWidget2(r.text.QWidget, 1)
	r.set("", false, false)
	return r
}

// set shows msg; an empty msg clears the line.
func (r *resultLine) set(msg string, failed, busy bool) {
	r.failed, r.busy = failed, busy
	r.icon.SetVisible(msg != "")
	name := "kitStrong"
	if failed {
		name = "kitError"
	}
	kit.Restyle(r.text.QWidget, name)
	r.text.SetText(msg)
	r.text.SetToolTip(msg)
	r.icon.Update()
}

func (r *resultLine) paintIcon(p *qt.QPainter) {
	pal := ui.Colors()
	box := image.Rect(0, 0, resultIconDp, resultIconDp)
	if r.busy {
		ui.PaintSpinner(p, box.Inset(2), pal.Accent)
		return
	}
	icon, fg := icons.ActionDone, pal.Accent
	if r.failed {
		icon, fg = icons.AlertErrorOutline, pal.Danger
	}
	ui.Icon(icon, resultIconDp, fg).Paint2(p, 0, 0, resultIconDp, resultIconDp)
}
