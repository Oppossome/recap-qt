package editor

import (
	"fmt"
	"image"
	"image/color"
	"strconv"

	"gioui.org/io/event"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// toolInfo describes a toolbar tool button.
type toolInfo struct {
	tool Tool
	icon *widget.Icon
	key  string // keyboard shortcut
}

var tools = []toolInfo{
	{ToolSelect, mustIcon(icons.ActionPanTool), "V"},
	{ToolArrow, mustIcon(icons.NavigationArrowForward), "A"},
	{ToolLine, mustIcon(icons.ContentRemove), "L"},
	{ToolRect, mustIcon(icons.ImageCropSquare), "R"},
	{ToolEllipse, mustIcon(icons.ImagePanoramaFishEye), "O"},
	{ToolPen, mustIcon(icons.ContentCreate), "P"},
	{ToolHighlighter, mustIcon(icons.EditorHighlight), "H"},
	{ToolText, mustIcon(icons.EditorTextFields), "T"},
	{ToolCounter, mustIcon(icons.ImageLooksOne), "N"},
	{ToolBlur, mustIcon(icons.ImageBlurOn), "B"},
	{ToolPixelate, mustIcon(icons.ImageGridOn), "X"},
}

var (
	undoIcon   = mustIcon(icons.ContentUndo)
	redoIcon   = mustIcon(icons.ContentRedo)
	copyIcon   = mustIcon(icons.ContentContentCopy)
	saveIcon   = mustIcon(icons.ContentSave)
	cancelIcon = mustIcon(icons.NavigationClose)
	commitIcon = mustIcon(icons.ActionDone)
	minusIcon  = mustIcon(icons.ContentRemove)
	plusIcon   = mustIcon(icons.ContentAdd)
)

func mustIcon(data []byte) *widget.Icon {
	ic, err := widget.NewIcon(data)
	if err != nil {
		panic(fmt.Sprintf("load icon: %v", err))
	}
	return ic
}

var (
	toolbarBg     = color.NRGBA{R: 0x24, G: 0x26, B: 0x2b, A: 0xff}
	toolbarBorder = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x1c}
	buttonHover   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x14}
	buttonActive  = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x2c}
	separatorFg   = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x20}
	disabledFg    = color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x40}
)

// Action is a request from the toolbar or keyboard to finish the capture.
type Action int

// Toolbar/keyboard actions.
const (
	ActionNone Action = iota
	// ActionCommit saves, copies and shows the Quick Access popup (Enter).
	ActionCommit
	// ActionCopy copies only (Ctrl+C).
	ActionCopy
	// ActionSave saves only (Ctrl+S).
	ActionSave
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

// Toolbar is the floating annotation toolbar.
type Toolbar struct {
	th *material.Theme

	tools                      [ToolPixelate + 1]widget.Clickable
	fgBtn, bgBtn               widget.Clickable
	swatches                   [8]widget.Clickable
	noFillSwatch               widget.Clickable
	widths                     [3]widget.Clickable
	sizeDown, sizeUp, sizeBtn  widget.Clickable
	sizeItems                  [10]widget.Clickable
	undo, redo                 widget.Clickable
	cancel, copy, save, commit widget.Clickable

	target  colorTarget // which colour the swatches set
	open    popover
	picker  ColorPicker
	sizeTag int // event tag for the size list panel

	// Anchors of the colour and size controls, relative to the toolbar.
	colorAnchor, sizeAnchor image.Rectangle
	size                    image.Point
}

// PopoverOpen reports whether a picker or size list is showing.
func (t *Toolbar) PopoverOpen() bool { return t.open != popoverNone }

// ClosePopover closes an open popover and reports whether one was open.
func (t *Toolbar) ClosePopover() bool {
	if t.open == popoverNone {
		return false
	}
	t.open = popoverNone
	t.picker.hexActive = false
	return true
}

// FocusTag returns the widget that needs keyboard focus inside the toolbar
// (the picker's hex field while editing), or nil.
func (t *Toolbar) FocusTag() event.Tag {
	if t.open == popoverPicker {
		return t.picker.FocusTag()
	}
	return nil
}

// Update applies toolbar clicks to ctrl and returns any finishing action.
func (t *Toolbar) Update(gtx layout.Context, ctrl *Controller) Action {
	if t.target == targetBackground && !ctrl.FillApplies() {
		t.target = targetForeground
		if t.open == popoverPicker && t.picker.target == targetBackground {
			t.ClosePopover()
		}
	}
	for i, info := range tools {
		if t.tools[i].Clicked(gtx) {
			ctrl.SetTool(info.tool)
		}
	}
	t.updateColors(gtx, ctrl)
	if ctrl.WidthApplies() {
		for i, w := range Widths {
			if t.widths[i].Clicked(gtx) {
				ctrl.SetWidth(w)
			}
		}
	}
	t.updateSizes(gtx, ctrl)
	if t.undo.Clicked(gtx) {
		ctrl.Undo()
	}
	if t.redo.Clicked(gtx) {
		ctrl.Redo()
	}
	switch {
	case t.commit.Clicked(gtx):
		return ActionCommit
	case t.copy.Clicked(gtx):
		return ActionCopy
	case t.save.Clicked(gtx):
		return ActionSave
	case t.cancel.Clicked(gtx):
		return ActionCancel
	}
	return ActionNone
}

// updateColors applies colour button, swatch and picker changes. When no
// colour applies the controls are hidden, so an open picker is closed.
func (t *Toolbar) updateColors(gtx layout.Context, ctrl *Controller) {
	if !ctrl.ColorApplies() {
		if t.open == popoverPicker {
			t.ClosePopover()
		}
		return
	}
	if t.fgBtn.Clicked(gtx) {
		t.selectTarget(targetForeground)
	}
	if t.bgBtn.Clicked(gtx) && ctrl.FillApplies() {
		t.selectTarget(targetBackground)
	}
	for i, c := range Palette {
		if t.swatches[i].Clicked(gtx) {
			t.setTarget(ctrl, c)
		}
	}
	if t.noFillSwatch.Clicked(gtx) && t.target == targetBackground {
		ctrl.SetBackground(NoFill)
	}
	if t.open == popoverPicker {
		t.picker.Update(gtx, controllerColor{ctrl, t.picker.target})
	}
}

// selectTarget makes target the swatch target; clicking the current target
// again toggles its colour picker.
func (t *Toolbar) selectTarget(target colorTarget) {
	if t.target != target {
		t.target = target
		if t.open == popoverPicker {
			t.picker.open(target)
		}
		return
	}
	if t.open == popoverPicker {
		t.ClosePopover()
		return
	}
	t.open = popoverPicker
	t.picker.open(target)
}

func (t *Toolbar) setTarget(ctrl *Controller, c color.NRGBA) {
	if t.target == targetBackground {
		ctrl.SetBackground(c)
	} else {
		ctrl.SetForeground(c)
	}
}

func (t *Toolbar) updateSizes(gtx layout.Context, ctrl *Controller) {
	if t.sizeDown.Clicked(gtx) {
		ctrl.StepFontSize(-1)
	}
	if t.sizeUp.Clicked(gtx) {
		ctrl.StepFontSize(1)
	}
	if t.sizeBtn.Clicked(gtx) {
		if t.open == popoverSizes {
			t.ClosePopover()
		} else {
			t.open = popoverSizes
		}
	}
	for i, s := range FontSizes {
		if t.sizeItems[i].Clicked(gtx) {
			ctrl.SetFontSize(s)
			t.ClosePopover()
		}
	}
	if t.open == popoverSizes && !ctrl.TextOptionsVisible() {
		t.ClosePopover()
	}
}

// toolbarSingleRowDp is the width needed to lay all controls out in one row.
const toolbarSingleRowDp = 1080

// Layout draws the toolbar as a rounded floating panel at the current
// offset. It wraps onto two rows when the available width is too small.
func (t *Toolbar) Layout(gtx layout.Context, ctrl *Controller) layout.Dimensions {
	if t.th == nil {
		t.th = ui.NewTheme()
	}
	twoRows := gtx.Constraints.Max.X < gtx.Dp(toolbarSingleRowDp)
	gtx.Constraints.Min = image.Point{}
	pad := gtx.Dp(6)

	first, second := t.toolGroup(ctrl), t.actionGroup(ctrl)
	if !twoRows {
		first = append(append(first, sepItem()), second...)
		second = nil
	}
	macro := op.Record(gtx.Ops)
	d1 := hrow(gtx, image.Pt(pad, pad), first)
	size := d1.Add(image.Pt(2*pad, 2*pad))
	if second != nil {
		d2 := hrow(gtx, image.Pt(pad, pad+d1.Y), second)
		size = image.Pt(max(d1.X, d2.X)+2*pad, d1.Y+d2.Y+2*pad)
	}
	call := macro.Stop()

	r := image.Rectangle{Max: size}
	radius := gtx.Dp(10)
	ui.FillRRect(gtx.Ops, r, radius, toolbarBg)
	paint.FillShape(gtx.Ops, toolbarBorder, clip.Stroke{Path: clip.UniformRRect(r, radius).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}.Op())
	// The panel background swallows clicks so they do not draw shapes.
	swallow(gtx, t, clip.UniformRRect(r, radius))
	call.Add(gtx.Ops)
	t.size = size
	return layout.Dimensions{Size: size}
}

// rowItem is one control in a toolbar row; anchor, if set, receives the
// control's position relative to the toolbar.
type rowItem struct {
	w      layout.Widget
	anchor *image.Rectangle
}

// hrow lays items out left to right, vertically centred, starting at
// origin, and records anchors. It returns the row size.
func hrow(gtx layout.Context, origin image.Point, items []rowItem) image.Point {
	calls := make([]op.CallOp, len(items))
	dims := make([]image.Point, len(items))
	h := 0
	for i, it := range items {
		m := op.Record(gtx.Ops)
		dims[i] = it.w(gtx).Size
		calls[i] = m.Stop()
		h = max(h, dims[i].Y)
	}
	x := 0
	for i, it := range items {
		pos := origin.Add(image.Pt(x, (h-dims[i].Y)/2))
		st := op.Offset(pos).Push(gtx.Ops)
		calls[i].Add(gtx.Ops)
		st.Pop()
		if it.anchor != nil {
			*it.anchor = image.Rectangle{Min: pos, Max: pos.Add(dims[i])}
		}
		x += dims[i].X
	}
	return image.Pt(x, h)
}

func sepItem() rowItem {
	return rowItem{w: func(gtx layout.Context) layout.Dimensions {
		w, h := max(1, gtx.Dp(1)), gtx.Dp(24)
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			ui.FillRect(gtx.Ops, image.Rect(0, 0, w, h), separatorFg)
			return layout.Dimensions{Size: image.Pt(w, h)}
		})
	}}
}

func (t *Toolbar) toolGroup(ctrl *Controller) []rowItem {
	var items []rowItem
	for i, info := range tools {
		items = append(items, rowItem{w: func(gtx layout.Context) layout.Dimensions {
			return iconButton(gtx, &t.tools[i], info.icon, ctrl.Tool() == info.tool, true)
		}})
	}
	if !ctrl.ColorApplies() {
		return items
	}
	items = append(items, sepItem(),
		rowItem{w: func(gtx layout.Context) layout.Dimensions { return t.colorButtons(gtx, ctrl) }, anchor: &t.colorAnchor})
	for i, c := range Palette {
		items = append(items, rowItem{w: func(gtx layout.Context) layout.Dimensions {
			return swatch(gtx, &t.swatches[i], c)
		}})
	}
	items = append(items, rowItem{w: func(gtx layout.Context) layout.Dimensions {
		return t.noFillButton(gtx)
	}})
	return items
}

func (t *Toolbar) actionGroup(ctrl *Controller) []rowItem {
	hist := ctrl.History()
	var items []rowItem
	if ctrl.WidthApplies() {
		for i, w := range Widths {
			items = append(items, rowItem{w: func(gtx layout.Context) layout.Dimensions {
				return widthButton(gtx, &t.widths[i], i, ctrl.Width() == w)
			}})
		}
	}
	if ctrl.TextOptionsVisible() {
		if len(items) > 0 {
			items = append(items, sepItem())
		}
		items = append(items,
			rowItem{w: func(gtx layout.Context) layout.Dimensions { return t.sizeControl(gtx, ctrl) }, anchor: &t.sizeAnchor})
	}
	icon := func(c *widget.Clickable, ic *widget.Icon, active, enabled bool) rowItem {
		return rowItem{w: func(gtx layout.Context) layout.Dimensions {
			return iconButton(gtx, c, ic, active, enabled)
		}}
	}
	if len(items) > 0 {
		items = append(items, sepItem())
	}
	return append(items,
		icon(&t.undo, undoIcon, false, hist.CanUndo()),
		icon(&t.redo, redoIcon, false, hist.CanRedo()),
		sepItem(),
		icon(&t.cancel, cancelIcon, false, true),
		icon(&t.copy, copyIcon, false, true),
		icon(&t.save, saveIcon, false, true),
		icon(&t.commit, commitIcon, true, true), // highlighted: Enter
	)
}

// colorButtons draws the overlapping foreground (front, top-left) and
// background (back, bottom-right) colour buttons.
func (t *Toolbar) colorButtons(gtx layout.Context, ctrl *Controller) layout.Dimensions {
	size := image.Pt(gtx.Dp(44), gtx.Dp(34))
	sq := gtx.Dp(22)
	bgAt := image.Pt(size.X-sq-gtx.Dp(4), size.Y-sq-gtx.Dp(2))
	fgAt := image.Pt(gtx.Dp(4), gtx.Dp(2))

	square := func(btn *widget.Clickable, at image.Point, c color.NRGBA, targeted, enabled bool) {
		st := op.Offset(at).Push(gtx.Ops)
		bgtx := gtx
		bgtx.Constraints = layout.Exact(image.Pt(sq, sq))
		if !enabled {
			bgtx = bgtx.Disabled()
		}
		btn.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
			r := image.Rectangle{Max: image.Pt(sq, sq)}
			radius := gtx.Dp(5)
			ring := ui.Text
			if targeted {
				ring = ui.Accent
			}
			ui.FillRRect(gtx.Ops, r, radius, ring)
			inner := r.Inset(gtx.Dp(2))
			if c.A == 0 {
				drawNoFill(gtx, inner, false)
			} else {
				cl := clip.UniformRRect(inner, gtx.Dp(3)).Push(gtx.Ops)
				checker(gtx, inner, gtx.Dp(4))
				ui.FillRect(gtx.Ops, inner, c)
				cl.Pop()
			}
			if !enabled {
				ui.FillRRect(gtx.Ops, r, radius, color.NRGBA{R: 0x24, G: 0x26, B: 0x2b, A: 0xb0})
			} else {
				pointer.CursorPointer.Add(gtx.Ops)
			}
			return layout.Dimensions{Size: r.Max}
		})
		st.Pop()
	}
	fillOK := ctrl.FillApplies()
	square(&t.bgBtn, bgAt, ctrl.Background(), t.target == targetBackground, fillOK)
	square(&t.fgBtn, fgAt, ctrl.Foreground(), t.target == targetForeground, true)
	return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Dimensions{Size: size}
	})
}

func (t *Toolbar) noFillButton(gtx layout.Context) layout.Dimensions {
	size := gtx.Dp(26)
	enabled := t.target == targetBackground
	if !enabled {
		gtx = gtx.Disabled()
	}
	return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size, size))
		return t.noFillSwatch.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			r := image.Rect(gtx.Dp(3), gtx.Dp(3), size-gtx.Dp(3), size-gtx.Dp(3))
			drawNoFill(gtx, r, enabled && t.noFillSwatch.Hovered())
			if !enabled {
				ui.FillRect(gtx.Ops, r.Inset(-1), color.NRGBA{R: 0x24, G: 0x26, B: 0x2b, A: 0xb0})
			} else {
				pointer.CursorPointer.Add(gtx.Ops)
			}
			return layout.Dimensions{Size: image.Pt(size, size)}
		})
	})
}

// sizeControl draws "− [24 ▾] +".
func (t *Toolbar) sizeControl(gtx layout.Context, ctrl *Controller) layout.Dimensions {
	small := func(btn *widget.Clickable, ic *widget.Icon) layout.FlexChild {
		return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			size := gtx.Dp(26)
			gtx.Constraints = layout.Exact(image.Pt(size, size))
			return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				if btn.Hovered() {
					ui.FillRRect(gtx.Ops, image.Rectangle{Max: image.Pt(size, size)}, gtx.Dp(5), buttonHover)
				}
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					s := gtx.Dp(16)
					gtx.Constraints = layout.Exact(image.Pt(s, s))
					return ic.Layout(gtx, ui.Text)
				})
			})
		})
	}
	label := strconv.FormatFloat(ctrl.FontSize(), 'f', -1, 64) + " ▾"
	return layout.Flex{Alignment: layout.Middle}.Layout(gtx,
		small(&t.sizeDown, minusIcon),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			w, h := gtx.Dp(54), gtx.Dp(28)
			gtx.Constraints = layout.Exact(image.Pt(w, h))
			return t.sizeBtn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				pointer.CursorPointer.Add(gtx.Ops)
				bg := buttonHover
				if t.open == popoverSizes || t.sizeBtn.Hovered() {
					bg = buttonActive
				}
				ui.FillRRect(gtx.Ops, image.Rectangle{Max: image.Pt(w, h)}, gtx.Dp(6), bg)
				return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					l := material.Label(t.th, unit.Sp(13), label)
					l.Color = ui.Text
					l.MaxLines = 1
					return l.Layout(gtx)
				})
			})
		}),
		small(&t.sizeUp, plusIcon),
	)
}

// LayoutPopover draws the open popover anchored to its toolbar control.
// origin is the toolbar's position and win the window size.
func (t *Toolbar) LayoutPopover(gtx layout.Context, ctrl *Controller, origin image.Point) {
	if t.open == popoverNone {
		return
	}
	if t.th == nil {
		t.th = ui.NewTheme()
	}
	anchor := t.colorAnchor
	if t.open == popoverSizes {
		anchor = t.sizeAnchor
	}
	macro := op.Record(gtx.Ops)
	var dims layout.Dimensions
	pgtx := gtx
	pgtx.Constraints.Min = image.Point{}
	if t.open == popoverPicker {
		dims = t.picker.Layout(pgtx, t.th)
	} else {
		dims = t.layoutSizeList(pgtx, ctrl)
	}
	call := macro.Stop()

	toolbar := image.Rectangle{Min: origin, Max: origin.Add(t.size)}
	pos := placePopover(anchor.Add(origin), toolbar, dims.Size, gtx.Constraints.Max, gtx.Dp(8))
	st := op.Offset(pos).Push(gtx.Ops)
	call.Add(gtx.Ops)
	st.Pop()
}

// placePopover positions a popover of size above the toolbar, left-aligned
// with its anchor control; below the toolbar when there is no room above.
// It is kept inside the window.
func placePopover(anchor, toolbar image.Rectangle, size, win image.Point, gap int) image.Point {
	x := max(gap, min(anchor.Min.X, win.X-size.X-gap))
	y := toolbar.Min.Y - gap - size.Y
	if y < gap {
		y = toolbar.Max.Y + gap
	}
	y = max(0, min(y, win.Y-size.Y))
	return image.Pt(max(0, x), y)
}

func (t *Toolbar) layoutSizeList(gtx layout.Context, ctrl *Controller) layout.Dimensions {
	pad := gtx.Dp(6)
	itemW, itemH := gtx.Dp(64), gtx.Dp(28)
	cur := ctrl.FontSize()

	macro := op.Record(gtx.Ops)
	for i, s := range FontSizes {
		st := op.Offset(image.Pt(pad, pad+i*itemH)).Push(gtx.Ops)
		igtx := gtx
		igtx.Constraints = layout.Exact(image.Pt(itemW, itemH))
		t.sizeItems[i].Layout(igtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			r := image.Rectangle{Max: image.Pt(itemW, itemH)}
			switch {
			case s == cur:
				ui.FillRRect(gtx.Ops, r, gtx.Dp(5), ui.Accent)
			case t.sizeItems[i].Hovered():
				ui.FillRRect(gtx.Ops, r, gtx.Dp(5), buttonHover)
			}
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				l := material.Label(t.th, unit.Sp(13), strconv.FormatFloat(s, 'f', -1, 64))
				l.Color = ui.Text
				l.Alignment = text.Middle
				return l.Layout(gtx)
			})
		})
		st.Pop()
	}
	call := macro.Stop()

	size := image.Pt(itemW+2*pad, len(FontSizes)*itemH+2*pad)
	panel := image.Rectangle{Max: size}
	radius := gtx.Dp(8)
	ui.FillRRect(gtx.Ops, panel, radius, toolbarBg)
	paint.FillShape(gtx.Ops, toolbarBorder, clip.Stroke{Path: clip.UniformRRect(panel, radius).Path(gtx.Ops), Width: float32(max(1, gtx.Dp(1)))}.Op())
	swallow(gtx, &t.sizeTag, clip.UniformRRect(panel, radius))
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: size}
}

func iconButton(gtx layout.Context, btn *widget.Clickable, icon *widget.Icon, active, enabled bool) layout.Dimensions {
	size := gtx.Dp(34)
	fg := ui.Text
	if !enabled {
		gtx = gtx.Disabled()
		fg = disabledFg
	}
	return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size, size))
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			r := image.Rectangle{Max: image.Pt(size, size)}
			switch {
			case active:
				ui.FillRRect(gtx.Ops, r, gtx.Dp(6), ui.Accent)
			case enabled && btn.Hovered():
				ui.FillRRect(gtx.Ops, r, gtx.Dp(6), buttonHover)
			}
			if enabled {
				pointer.CursorPointer.Add(gtx.Ops)
			}
			iconSize := gtx.Dp(20)
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints = layout.Exact(image.Pt(iconSize, iconSize))
				return icon.Layout(gtx, fg)
			})
		})
	})
}

func swatch(gtx layout.Context, btn *widget.Clickable, c color.NRGBA) layout.Dimensions {
	size := gtx.Dp(26)
	return layout.Inset{Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size, size))
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			inset := gtx.Dp(3)
			if btn.Hovered() {
				inset = gtx.Dp(2)
			}
			inner := image.Rect(inset, inset, size-inset, size-inset)
			paint.FillShape(gtx.Ops, toolbarBg, clip.Ellipse(inner).Op(gtx.Ops))
			inner = inner.Inset(gtx.Dp(2))
			paint.FillShape(gtx.Ops, c, clip.Ellipse(inner).Op(gtx.Ops))
			return layout.Dimensions{Size: image.Pt(size, size)}
		})
	})
}

func widthButton(gtx layout.Context, btn *widget.Clickable, i int, active bool) layout.Dimensions {
	size := gtx.Dp(30)
	return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints = layout.Exact(image.Pt(size, size))
		return btn.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			pointer.CursorPointer.Add(gtx.Ops)
			r := image.Rectangle{Max: image.Pt(size, size)}
			switch {
			case active:
				ui.FillRRect(gtx.Ops, r, gtx.Dp(6), buttonActive)
			case btn.Hovered():
				ui.FillRRect(gtx.Ops, r, gtx.Dp(6), buttonHover)
			}
			d := gtx.Dp(unit.Dp(4 + 4*i))
			off := (size - d) / 2
			paint.FillShape(gtx.Ops, ui.Text, clip.Ellipse{Min: image.Pt(off, off), Max: image.Pt(off+d, off+d)}.Op(gtx.Ops))
			return layout.Dimensions{Size: r.Max}
		})
	})
}
