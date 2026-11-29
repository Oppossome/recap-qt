package editor

import (
	"image"
	"image/color"
	"strconv"

	"github.com/diamondburned/gotk4/pkg/cairo"
	"github.com/diamondburned/gotk4/pkg/gdk/v4"
	"github.com/diamondburned/gotk4/pkg/gtk/v4"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// toolInfo describes a toolbar tool button.
type toolInfo struct {
	tool   Tool
	icon   []byte
	keyval uint // keyboard shortcut
	name   string
}

var tools = []toolInfo{
	{ToolSelect, icons.ActionPanTool, gdk.KEY_v, "Select (V)"},
	{ToolArrow, icons.NavigationArrowForward, gdk.KEY_a, "Arrow (A)"},
	{ToolLine, icons.ContentRemove, gdk.KEY_l, "Line (L)"},
	{ToolRect, icons.ImageCropSquare, gdk.KEY_r, "Rectangle (R)"},
	{ToolEllipse, icons.ImagePanoramaFishEye, gdk.KEY_o, "Ellipse (O)"},
	{ToolPen, icons.ContentCreate, gdk.KEY_p, "Pen (P)"},
	{ToolHighlighter, icons.EditorHighlight, gdk.KEY_h, "Highlighter (H)"},
	{ToolText, icons.EditorTextFields, gdk.KEY_t, "Text (T)"},
	{ToolCounter, icons.ImageLooksOne, gdk.KEY_n, "Counter (N)"},
	{ToolBlur, icons.ImageBlurOn, gdk.KEY_b, "Blur (B)"},
	{ToolPixelate, icons.ImageGridOn, gdk.KEY_x, "Pixelate (X)"},
}

// Action is a request from the toolbar or keyboard to finish the capture.
type Action int

// Toolbar/keyboard actions.
const (
	ActionNone Action = iota
	// ActionCommit saves, copies and shows the Quick Access popup (Enter).
	ActionCommit
	// ActionPin pins the capture without saving or copying (Ctrl+P).
	ActionPin
	// ActionCancel abandons the capture.
	ActionCancel
)

// popover is the toolbar's open popup panel.
type popover int

const (
	popoverNone popover = iota
	popoverPicker
	popoverSizes
)

// toolbarState is the toolbar's own state, independent of GTK.
type toolbarState struct {
	target       colorTarget // which colour the swatches set
	open         popover
	pickerTarget colorTarget // which colour the open picker edits
}

// selectTarget makes target the swatch target; clicking the current target
// again toggles its colour picker.
func (s *toolbarState) selectTarget(target colorTarget) {
	if s.target != target {
		s.target = target
		if s.open == popoverPicker {
			s.pickerTarget = target
		}
		return
	}
	if s.open == popoverPicker {
		s.open = popoverNone
		return
	}
	s.open = popoverPicker
	s.pickerTarget = target
}

// reconcile adapts the state to the current tool: the background target
// falls back to the foreground when fill does not apply, and popovers for
// controls that are hidden close.
func (s *toolbarState) reconcile(ctrl *Controller) {
	if s.target == targetBackground && !ctrl.FillApplies() {
		s.target = targetForeground
		if s.open == popoverPicker && s.pickerTarget == targetBackground {
			s.open = popoverNone
		}
	}
	if s.open == popoverPicker && !ctrl.ColorApplies() {
		s.open = popoverNone
	}
	if s.open == popoverSizes && !ctrl.TextOptionsVisible() {
		s.open = popoverNone
	}
}

// setTargetColor sets the targeted colour, as a swatch click does.
func (s *toolbarState) setTargetColor(ctrl *Controller, c color.NRGBA) {
	if s.target == targetBackground {
		ctrl.SetBackground(c)
	} else {
		ctrl.SetForeground(c)
	}
}

// sections are the toolbar groups shown besides the tools and actions.
type sections struct {
	colors, widths, text bool
}

func sectionsFor(ctrl *Controller) sections {
	return sections{colors: ctrl.ColorApplies(), widths: ctrl.WidthApplies(), text: ctrl.TextOptionsVisible()}
}

// Toolbar is the floating annotation toolbar. It is only used on the GTK
// main thread.
type Toolbar struct {
	toolbarState
	ctrl     *Controller
	onAction func(Action)
	onChange func()

	box, row1, row2 *gtk.Box
	midSep          *gtk.Separator
	toolBtns        []*gtk.ToggleButton
	colorSection    *gtk.Box
	colorBtns       *gtk.DrawingArea
	noFillBtn       *gtk.Button
	widthSection    *gtk.Box
	widthBtns       []*gtk.Button
	textSection     *gtk.Box
	sizeBtn         *gtk.Button
	undoBtn         *gtk.Button
	redoBtn         *gtk.Button
	picker          *ColorPicker
	pickerPop       *gtk.Popover
	sizePop         *gtk.Popover
	sizeItems       []*gtk.Button
}

// NewToolbar builds the toolbar for ctrl. onAction receives Commit and
// Cancel; onChange runs after every change the toolbar makes to ctrl.
func NewToolbar(ctrl *Controller, onAction func(Action), onChange func()) *Toolbar {
	t := &Toolbar{ctrl: ctrl, onAction: onAction, onChange: onChange}
	t.row1 = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.row2 = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.midSep = ui.NewSeparator()
	t.box = ui.NewToolbar()
	t.box.Append(t.row1)
	t.box.Append(t.midSep)
	t.box.Append(t.row2)

	for i, info := range tools {
		btn := ui.NewIconToggle(info.icon, info.name)
		if i > 0 {
			btn.SetGroup(t.toolBtns[0]) // GTK keeps exactly one tool active
		}
		btn.ConnectToggled(func() {
			// Sync activating the current tool changes nothing here.
			if btn.Active() && t.ctrl.Tool() != info.tool {
				t.ctrl.SetTool(info.tool)
				t.changed()
			}
		})
		t.toolBtns = append(t.toolBtns, btn)
		t.row1.Append(btn)
	}
	t.row1.Append(t.buildColors())
	t.row2.Append(t.buildWidths())
	t.row2.Append(t.buildText())
	t.undoBtn = ui.NewIconButton(icons.ContentUndo, "Undo (Ctrl+Z)", func() { t.ctrl.Undo(); t.changed() })
	t.redoBtn = ui.NewIconButton(icons.ContentRedo, "Redo (Ctrl+Shift+Z)", func() { t.ctrl.Redo(); t.changed() })
	cancel := ui.NewIconButton(icons.NavigationClose, "Cancel (Esc)", func() { t.onAction(ActionCancel) })
	commit := ui.NewIconButton(icons.ActionDone, "Done (Enter)", func() { t.onAction(ActionCommit) })
	ui.SetActive(&commit.Widget, true) // highlighted: Enter
	for _, w := range []gtk.Widgetter{t.undoBtn, t.redoBtn, ui.NewSeparator(), cancel, commit} {
		t.row2.Append(w)
	}

	// The panel swallows clicks so they do not draw shapes underneath.
	t.box.AddController(gtk.NewGestureClick())
	t.box.SetCursor(ui.Cursor("default"))
	t.Sync()
	return t
}

// Widget is the toolbar panel.
func (t *Toolbar) Widget() *gtk.Box { return t.box }

// toolbarSingleRowDp is the width needed to lay all controls out in one row.
const toolbarSingleRowDp = 1080

// Fit lays the toolbar out in one row when width (logical pixels) allows,
// else in two.
func (t *Toolbar) Fit(width int) {
	if width >= toolbarSingleRowDp {
		t.box.SetOrientation(gtk.OrientationHorizontal)
		t.midSep.SetVisible(true)
		return
	}
	t.box.SetOrientation(gtk.OrientationVertical)
	t.midSep.SetVisible(false)
}

// PopoverOpen reports whether a picker or size list is showing.
func (t *Toolbar) PopoverOpen() bool { return t.open != popoverNone }

// ClosePopover closes an open popover and reports whether one was open.
func (t *Toolbar) ClosePopover() bool {
	if t.open == popoverNone {
		return false
	}
	t.open = popoverNone
	t.syncPopovers()
	return true
}

// changed syncs the toolbar after it changed ctrl and tells the host.
func (t *Toolbar) changed() {
	t.Sync()
	if t.onChange != nil {
		t.onChange()
	}
}

// Sync updates every control from the controller, for example after a
// shortcut or a click on the canvas changed it.
func (t *Toolbar) Sync() {
	t.reconcile(t.ctrl)

	for i, info := range tools {
		if t.ctrl.Tool() == info.tool {
			t.toolBtns[i].SetActive(true)
		}
	}
	s := sectionsFor(t.ctrl)
	t.colorSection.SetVisible(s.colors)
	t.widthSection.SetVisible(s.widths)
	t.textSection.SetVisible(s.text)
	t.noFillBtn.SetSensitive(t.target == targetBackground)
	t.colorBtns.QueueDraw()
	for i, w := range Widths {
		ui.SetActive(&t.widthBtns[i].Widget, t.ctrl.Width() == w)
	}
	t.sizeBtn.SetLabel(strconv.FormatFloat(t.ctrl.FontSize(), 'f', -1, 64) + " ▾")
	for i, size := range FontSizes {
		ui.SetActive(&t.sizeItems[i].Widget, t.ctrl.FontSize() == size)
	}
	hist := t.ctrl.History()
	t.undoBtn.SetSensitive(hist.CanUndo())
	t.redoBtn.SetSensitive(hist.CanRedo())
	t.syncPopovers()
}

// syncPopovers shows the popover the state asks for.
func (t *Toolbar) syncPopovers() {
	if t.pickerPop == nil {
		return // not built (tests use the state alone)
	}
	if t.open == popoverPicker {
		t.picker.Bind(controllerColor{t.ctrl, t.pickerTarget})
		if !t.pickerPop.Visible() {
			t.pickerPop.Popup()
		}
	} else if t.pickerPop.Visible() {
		t.pickerPop.Popdown()
	}
	if t.open == popoverSizes {
		if !t.sizePop.Visible() {
			t.sizePop.Popup()
		}
	} else if t.sizePop.Visible() {
		t.sizePop.Popdown()
	}
}

// Colour button squares within the colour control, in logical pixels.
var (
	colorBtnSize = image.Pt(44, 34)
	fgSquare     = image.Rect(4, 2, 26, 24)
	bgSquare     = image.Rect(18, 10, 40, 32)
)

func (t *Toolbar) buildColors() gtk.Widgetter {
	t.colorBtns = gtk.NewDrawingArea()
	t.colorBtns.SetContentWidth(colorBtnSize.X)
	t.colorBtns.SetContentHeight(colorBtnSize.Y)
	t.colorBtns.SetMarginEnd(4)
	t.colorBtns.SetVAlign(gtk.AlignCenter)
	t.colorBtns.SetCursor(ui.Cursor("pointer"))
	t.colorBtns.SetTooltipText("Stroke and fill colours: click to pick")
	t.colorBtns.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, _, _ int) { t.drawColorButtons(cr) })
	click := gtk.NewGestureClick()
	click.ConnectReleased(func(_ int, x, y float64) {
		p := image.Pt(int(x), int(y))
		switch {
		case p.In(fgSquare): // the foreground square is on top
			t.chooseTarget(targetForeground)
		case p.In(bgSquare) && t.ctrl.FillApplies():
			t.chooseTarget(targetBackground)
		}
	})
	t.colorBtns.AddController(click)

	t.picker = NewColorPicker(func() { t.changed() })
	t.pickerPop = gtk.NewPopover()
	t.pickerPop.SetChild(t.picker.Widget())
	t.pickerPop.SetParent(t.colorBtns)
	t.pickerPop.ConnectClosed(func() {
		if t.open == popoverPicker {
			t.open = popoverNone
		}
	})

	t.colorSection = gtk.NewBox(gtk.OrientationHorizontal, 0)
	t.colorSection.Append(ui.NewSeparator())
	t.colorSection.Append(t.colorBtns)
	for _, c := range Palette {
		t.colorSection.Append(t.swatch(c))
	}
	nf := gtk.NewDrawingArea()
	nf.SetContentWidth(20)
	nf.SetContentHeight(20)
	nf.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) { drawNoFill(cr, image.Rect(0, 0, w, h)) })
	t.noFillBtn = swatchButton(nf, "No fill")
	t.noFillBtn.ConnectClicked(func() {
		if t.target == targetBackground {
			t.ctrl.SetBackground(NoFill)
			t.changed()
		}
	})
	t.colorSection.Append(t.noFillBtn)
	return t.colorSection
}

// chooseTarget handles a click on a colour square.
func (t *Toolbar) chooseTarget(target colorTarget) {
	t.selectTarget(target)
	t.Sync()
}

// drawColorButtons draws the overlapping foreground (front, top-left) and
// background (back, bottom-right) colour squares.
func (t *Toolbar) drawColorButtons(cr *cairo.Context) {
	square := func(r image.Rectangle, c color.NRGBA, targeted, enabled bool) {
		ring := ui.Text
		if targeted {
			ring = ui.Accent
		}
		ui.FillRRect(cr, r, 5, ring)
		inner := r.Inset(2)
		if c.A == 0 {
			drawNoFill(cr, inner)
		} else {
			drawColorSwatch(cr, inner, 3, 4, c)
		}
		if !enabled {
			ui.FillRRect(cr, r, 5, disabledOverlay)
		}
	}
	square(bgSquare, t.ctrl.Background(), t.target == targetBackground, t.ctrl.FillApplies())
	square(fgSquare, t.ctrl.Foreground(), t.target == targetForeground, true)
}

// disabledOverlay greys out a disabled colour control.
var disabledOverlay = color.NRGBA{R: 0x24, G: 0x26, B: 0x2b, A: 0xb0}

func (t *Toolbar) swatch(c color.NRGBA) gtk.Widgetter {
	da := gtk.NewDrawingArea()
	da.SetContentWidth(20)
	da.SetContentHeight(20)
	da.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, w, h int) {
		ui.FillCircle(cr, float64(w)/2, float64(h)/2, float64(min(w, h))/2, c)
	})
	btn := swatchButton(da, FormatHex(c))
	btn.ConnectClicked(func() {
		t.setTargetColor(t.ctrl, c)
		t.changed()
	})
	return btn
}

func swatchButton(child gtk.Widgetter, tooltip string) *gtk.Button {
	btn := gtk.NewButton()
	btn.SetChild(child)
	btn.AddCSSClass("flat")
	btn.SetTooltipText(tooltip)
	btn.SetFocusOnClick(false)
	btn.SetVAlign(gtk.AlignCenter)
	btn.SetCursor(ui.Cursor("pointer"))
	return btn
}

func (t *Toolbar) buildWidths() gtk.Widgetter {
	t.widthSection = gtk.NewBox(gtk.OrientationHorizontal, 0)
	for i, w := range Widths {
		d := float64(4 + 4*i)
		da := gtk.NewDrawingArea()
		da.SetContentWidth(20)
		da.SetContentHeight(20)
		da.SetDrawFunc(func(_ *gtk.DrawingArea, cr *cairo.Context, cw, ch int) {
			ui.FillCircle(cr, float64(cw)/2, float64(ch)/2, d/2, ui.Text)
		})
		btn := gtk.NewButton()
		btn.SetChild(da)
		ui.StyleIconButton(&btn.Widget, "Stroke width "+strconv.FormatFloat(w, 'f', -1, 64))
		btn.ConnectClicked(func() {
			t.ctrl.SetWidth(w)
			t.changed()
		})
		t.widthBtns = append(t.widthBtns, btn)
		t.widthSection.Append(btn)
	}
	t.widthSection.Append(ui.NewSeparator())
	return t.widthSection
}

// buildText builds "− [24 ▾] +" and its list of preset sizes.
func (t *Toolbar) buildText() gtk.Widgetter {
	down := ui.NewIconButton(icons.ContentRemove, "Smaller text (Ctrl+Shift+,)", func() {
		t.ctrl.StepFontSize(-1)
		t.changed()
	})
	up := ui.NewIconButton(icons.ContentAdd, "Larger text (Ctrl+Shift+.)", func() {
		t.ctrl.StepFontSize(1)
		t.changed()
	})
	t.sizeBtn = gtk.NewButtonWithLabel("")
	t.sizeBtn.SetFocusOnClick(false)
	t.sizeBtn.SetVAlign(gtk.AlignCenter)
	t.sizeBtn.SetCursor(ui.Cursor("pointer"))
	t.sizeBtn.ConnectClicked(func() {
		if t.open == popoverSizes {
			t.open = popoverNone
		} else {
			t.open = popoverSizes
		}
		t.Sync()
	})

	list := gtk.NewBox(gtk.OrientationVertical, 0)
	for _, size := range FontSizes {
		item := gtk.NewButtonWithLabel(strconv.FormatFloat(size, 'f', -1, 64))
		item.AddCSSClass("flat")
		item.ConnectClicked(func() {
			t.ctrl.SetFontSize(size)
			t.open = popoverNone
			t.changed()
		})
		t.sizeItems = append(t.sizeItems, item)
		list.Append(item)
	}
	t.sizePop = gtk.NewPopover()
	t.sizePop.SetChild(list)
	t.sizePop.SetParent(t.sizeBtn)
	t.sizePop.ConnectClosed(func() {
		if t.open == popoverSizes {
			t.open = popoverNone
		}
	})

	t.textSection = gtk.NewBox(gtk.OrientationHorizontal, 0)
	for _, w := range []gtk.Widgetter{down, t.sizeBtn, up, ui.NewSeparator()} {
		t.textSection.Append(w)
	}
	return t.textSection
}

// Destroy unparents the popovers; call it before the toolbar's window is
// destroyed.
func (t *Toolbar) Destroy() {
	t.pickerPop.Unparent()
	t.sizePop.Unparent()
}
