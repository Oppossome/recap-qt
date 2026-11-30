package quickaccess

import (
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/kit"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

const (
	chipInsetDp    = 8   // chips and ✕ from the card's corner
	closeDp        = 24  // the ✕ button
	mainButtonDp   = 104 // minimum width of Copy and Save
	actionGapDp    = 10  // between the main buttons and the tool pill
	resultHeightDp = 22
	resultIconDp   = 14
)

// controls are the widgets over and under the card.
type controls struct {
	chips     *qt.QWidget
	chipsRow  *qt.QHBoxLayout
	chipTexts []string // what the chips show, to rebuild only on change

	overlay *qt.QWidget // over the card while hovered or using the keyboard
	copyBtn *qt.QPushButton
	saveBtn *qt.QPushButton
	tools   map[Outcome]*qt.QToolButton
	gifBtn  *qt.QToolButton
	close   *qt.QToolButton

	result     *qt.QWidget
	resultIcon *qt.QWidget
	resultText *qt.QLabel
	retry      *qt.QPushButton
}

// buildControls creates the chips, the actions and the result line.
func (p *popup) buildControls() {
	c := &p.c
	c.chips = qt.NewQWidget(p.win.QWidget)
	c.chips.SetAttribute(qt.WA_TransparentForMouseEvents)
	c.chipsRow = qt.NewQHBoxLayout(c.chips)
	c.chipsRow.SetContentsMargins(0, 0, 0, 0)
	c.chipsRow.SetSpacing(kit.S1)

	c.overlay = qt.NewQWidget(p.win.QWidget)
	col := qt.NewQVBoxLayout(c.overlay)
	col.SetContentsMargins(0, 0, 0, 0)
	col.SetSpacing(actionGapDp)
	col.AddStretch()
	mainRow := qt.NewQHBoxLayout2()
	mainRow.SetSpacing(kit.S2)
	mainRow.AddStretch()
	c.copyBtn = p.mainButton(p.copy)
	c.saveBtn = p.mainButton(p.saveOrReveal)
	mainRow.AddWidget(c.copyBtn.QWidget)
	mainRow.AddWidget(c.saveBtn.QWidget)
	mainRow.AddStretch()
	col.AddLayout(mainRow.QLayout)
	toolRow := qt.NewQHBoxLayout2()
	toolRow.AddStretch()
	toolRow.AddWidget(p.toolPill().QWidget)
	toolRow.AddStretch()
	col.AddLayout(toolRow.QLayout)
	col.AddStretch()

	c.close = kit.CloseButton(closeDp, "Close (Esc)")
	c.close.SetParent(c.overlay)
	c.close.OnClicked(func() { p.win.Close() })

	p.buildResult()
	p.layoutControls()
}

// mainButton is Copy or Save: a full-size button in the middle of the card.
func (p *popup) mainButton(do func()) *qt.QPushButton {
	b := kit.Button("")
	b.SetMinimumWidth(mainButtonDp)
	b.SetIconSize(qt.NewQSize2(16, 16))
	b.SetFocusPolicy(qt.NoFocus)
	ui.SetCursor(b.QWidget, qt.PointingHandCursor)
	b.OnClicked(do)
	return b
}

// toolPill holds the actions beyond Copy and Save that this item offers.
func (p *popup) toolPill() *kit.ToolPill {
	pill := kit.NewToolPill()
	p.c.tools = map[Outcome]*qt.QToolButton{}
	for _, t := range []struct {
		outcome Outcome
		icon    []byte
		tip     string
	}{
		{Edit, icons.ImageEdit, "Edit… (Ctrl+E)"},
		{Pin, icons.MapsPlace, "Pin (Ctrl+P)"},
		{OCR, icons.EditorTextFields, "Copy Text (Ctrl+Shift+C)"},
		{Trim, icons.ContentContentCut, "Trim… (Ctrl+T)"},
	} {
		if !offers(p.item, p.actions, t.outcome) {
			continue
		}
		o := t.outcome
		b := pill.AddTool(t.icon, t.tip, false)
		b.OnClicked(func() { p.finish(o) })
		p.c.tools[o] = b
	}
	if canConvert(p.item, p.actions) {
		p.c.gifBtn = pill.AddTool(icons.ActionGIF, "Convert to GIF (Ctrl+G)", false)
		p.c.gifBtn.OnClicked(p.convert)
	}
	return pill
}

// buildResult creates the line under the card, hidden until an action
// reports.
func (p *popup) buildResult() {
	c := &p.c
	c.result = qt.NewQWidget(p.win.QWidget)
	row := qt.NewQHBoxLayout(c.result)
	row.SetContentsMargins(2, 0, 2, 0)
	row.SetSpacing(6)
	c.resultIcon = qt.NewQWidget2()
	c.resultIcon.SetFixedSize2(resultIconDp, resultIconDp)
	c.resultIcon.OnPaintEvent(func(_ func(*qt.QPaintEvent), _ *qt.QPaintEvent) {
		painter := ui.NewPainter(c.resultIcon)
		defer painter.End()
		p.paintResultIcon(painter)
	})
	c.resultText = qt.NewQLabel2()
	c.resultText.SetMinimumWidth(1)
	c.retry = kit.LinkButton("Retry")
	c.retry.OnClicked(func() {
		if p.result.retry != nil {
			p.result.retry()
		}
	})
	row.AddWidget(c.resultIcon)
	row.AddWidget2(c.resultText.QWidget, 1)
	row.AddWidget(c.retry.QWidget)
	c.result.SetVisible(false)
}

// layoutControls places the chips, the actions and the result line for
// the current height.
func (p *popup) layoutControls() {
	c := &p.c
	card := p.cardRect()
	c.overlay.SetGeometry(card.Min.X, card.Min.Y, card.Dx(), card.Dy())
	c.close.Move(card.Dx()-chipInsetDp-closeDp, chipInsetDp)
	c.chips.Move(card.Min.X+chipInsetDp, card.Min.Y+chipInsetDp)
	c.result.SetGeometry(card.Min.X, card.Max.Y+resultDp-resultHeightDp, card.Dx(), resultHeightDp)
}

// actionsShown reports whether the actions cover the card.
func (p *popup) actionsShown() bool { return p.hovered || p.keyboard }

// sync brings every control in line with the popup's state.
func (p *popup) sync() {
	c := &p.c
	pal := ui.Colors()
	shown := p.actionsShown()
	c.overlay.SetVisible(shown)
	if shown {
		c.overlay.Raise()
	}

	primary := primaryAction(p.copied, p.savedPath != "")
	copyLabel := "Copy"
	if p.copied {
		copyLabel = "Copy again"
	}
	setMain(c.copyBtn, icons.ContentContentCopy, copyLabel, "Copy (Ctrl+C)", primary == mainCopy, !p.busy, pal)
	switch {
	case p.savedPath == "":
		setMain(c.saveBtn, icons.FileFileDownload, "Save", "Save (Ctrl+S)", primary == mainSave, !p.busy, pal)
	case p.actions.Reveal != nil:
		setMain(c.saveBtn, icons.FileFolderOpen, "Show", "Show in folder (Ctrl+S)", false, !p.busy, pal)
	default:
		setMain(c.saveBtn, icons.ActionDone, "Saved", p.savedPath, false, false, pal)
	}
	for _, b := range c.tools {
		b.SetEnabled(!p.busy)
	}
	if c.gifBtn != nil {
		c.gifBtn.SetVisible(canConvert(p.item, p.actions))
		c.gifBtn.SetEnabled(!p.busy)
	}

	p.syncChips()
	p.syncResult()
	ui.SetCursor(p.win.QWidget, p.dragCursor())
	p.win.Update()
}

// setMain styles Copy or Save.
func setMain(b *qt.QPushButton, icon []byte, text, tip string, primary, enabled bool, pal ui.Palette) {
	name, fg := "", pal.Fg
	if primary {
		name, fg = "kitPrimary", pal.AccentFg
	}
	kit.Restyle(b.QWidget, name)
	b.SetIcon(ui.Icon(icon, 16, fg))
	b.SetText(text)
	b.SetToolTip(tip)
	b.SetEnabled(enabled)
}

// chipTexts lists the chips for the popup's state: a recording's length
// and format, then what already happened to the capture.
func chipTexts(video *Video, copied, saved bool) []string {
	var chips []string
	if video != nil {
		chip := "▶ " + ui.FormatDuration(video.Duration.Round(time.Second))
		if ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(video.Path), ".")); ext != "" {
			chip += " · " + ext
		}
		chips = append(chips, chip)
	}
	if copied {
		chips = append(chips, "✓ Copied")
	}
	if saved {
		chips = append(chips, "✓ Saved")
	}
	return chips
}

func (p *popup) syncChips() {
	c := &p.c
	texts := chipTexts(p.item.Video, p.copied, p.savedPath != "")
	if slices.Equal(texts, c.chipTexts) {
		return
	}
	c.chipTexts = texts
	for c.chipsRow.Count() > 0 {
		if w := c.chipsRow.TakeAt(0).Widget(); w != nil {
			w.DeleteLater()
		}
	}
	for _, t := range texts {
		c.chipsRow.AddWidget(kit.Badge(t).QWidget)
	}
	c.chips.AdjustSize()
	c.chips.Raise()
}

func (p *popup) syncResult() {
	c := &p.c
	r := p.result
	c.result.SetVisible(r.text != "")
	if r.text == "" {
		return
	}
	name := "kitStrong"
	if r.failed {
		name = "kitError"
	}
	kit.Restyle(c.resultText.QWidget, name)
	width := cardWidthDp - resultIconDp - 6 - 4
	if r.failed && r.retry != nil {
		width -= c.retry.SizeHint().Width() + 6
	}
	c.resultText.SetText(c.resultText.FontMetrics().ElidedText(r.text, qt.ElideMiddle, width))
	c.resultText.SetToolTip(r.text)
	c.retry.SetVisible(r.failed && r.retry != nil && !p.busy)
	c.resultIcon.Update()
}

// paintResultIcon draws a spinner while busy, then a check or an error
// mark.
func (p *popup) paintResultIcon(painter *qt.QPainter) {
	pal := ui.Colors()
	size := image.Pt(resultIconDp, resultIconDp)
	if p.busy {
		pen := qt.NewQPen3(ui.QColor(pal.Accent))
		defer pen.Delete()
		pen.SetWidthF(2)
		pen.SetCapStyle(qt.RoundCap)
		painter.SetPenWithPen(pen)
		// Qt angles are in sixteenths of a degree; one turn every 900 ms.
		start := int(time.Now().UnixMilli()%900) * 360 * 16 / 900
		painter.DrawArc3(2, 2, size.X-4, size.Y-4, -start, 270*16)
		return
	}
	icon, fg := icons.ActionDone, pal.Accent
	if p.result.failed {
		icon, fg = icons.AlertErrorOutline, pal.Danger
	}
	ui.Icon(icon, resultIconDp, fg).Paint2(painter, 0, 0, size.X, size.Y)
}
