package editor

import (
	"fmt"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/kit"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

// ToolInfo describes a tool: its icon, key and name.
type ToolInfo struct {
	Tool Tool
	Icon []byte
	Key  qt.Key
	Name string
}

// Tools are the tools in toolbar order.
var Tools = []ToolInfo{
	{ToolSelect, icons.ActionPanTool, qt.Key_V, "Select"},
	{ToolArrow, icons.NavigationArrowForward, qt.Key_A, "Arrow"},
	{ToolLine, icons.ContentRemove, qt.Key_L, "Line"},
	{ToolRect, icons.ImageCropSquare, qt.Key_R, "Rectangle"},
	{ToolEllipse, icons.ImagePanoramaFishEye, qt.Key_O, "Ellipse"},
	{ToolPen, icons.ContentCreate, qt.Key_P, "Pen"},
	{ToolHighlighter, icons.EditorHighlight, qt.Key_H, "Highlighter"},
	{ToolText, icons.EditorTextFields, qt.Key_T, "Text"},
	{ToolCounter, icons.ImageLooksOne, qt.Key_N, "Counter"},
	{ToolBlur, icons.ImageBlurOn, qt.Key_B, "Blur"},
	{ToolPixelate, icons.ImageGridOn, qt.Key_X, "Pixelate"},
}

// ToolGroupStarts are the tools that begin a new group in the toolbar.
var ToolGroupStarts = map[Tool]bool{ToolArrow: true, ToolPen: true, ToolText: true, ToolBlur: true}

// ToolName is a tool's display name.
func ToolName(t Tool) string {
	for _, info := range Tools {
		if info.Tool == t {
			return info.Name
		}
	}
	return ""
}

// HandleKey applies an annotation shortcut from a Qt window: tool keys,
// Delete, undo/redo and font size steps. Enter and Esc are left to the
// window. It reports whether the key was used.
func HandleKey(k ui.Key, ctrl *Controller) bool {
	if k.Ctrl() {
		return handleShortcut(k, ctrl)
	}
	if !k.Plain() {
		return false
	}
	switch k.Code {
	case qt.Key_Backspace, qt.Key_Delete:
		ctrl.Delete()
		return true
	case qt.Key_Less:
		ctrl.StepFontSize(-1)
		return true
	case qt.Key_Greater:
		ctrl.StepFontSize(1)
		return true
	}
	if k.Shift() {
		return false
	}
	for _, info := range Tools {
		if k.Code == info.Key {
			ctrl.SetTool(info.Tool)
			return true
		}
	}
	return false
}

func handleShortcut(k ui.Key, ctrl *Controller) bool {
	switch k.Code {
	case qt.Key_Z:
		if k.Shift() {
			ctrl.Redo()
		} else {
			ctrl.Undo()
		}
	case qt.Key_Y:
		ctrl.Redo()
	default:
		return false
	}
	return true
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

// ToolButtons are the annotation tools plus undo and redo in a tool pill,
// shared by the editor window and the capture overlay.
type ToolButtons struct {
	ctrl       *Controller
	tools      map[Tool]*qt.QToolButton
	undo, redo *qt.QToolButton
}

// AddToolButtons appends the tools, then undo and redo, to pill. changed
// runs after a click changed the controller.
func AddToolButtons(pill *kit.ToolPill, ctrl *Controller, changed func()) *ToolButtons {
	b := &ToolButtons{ctrl: ctrl, tools: map[Tool]*qt.QToolButton{}}
	for i, info := range Tools {
		if i > 0 && ToolGroupStarts[info.Tool] {
			pill.AddSeparator()
		}
		key := qt.NewQKeySequence3(int(info.Key))
		btn := pill.AddTool(info.Icon, fmt.Sprintf("%s (%s)", info.Name, key.ToString()), true)
		key.Delete()
		btn.OnClicked(func() {
			ctrl.SetTool(info.Tool)
			changed()
		})
		b.tools[info.Tool] = btn
	}
	pill.AddSeparator()
	b.undo = pill.AddTool(icons.ContentUndo, "Undo (Ctrl+Z)", false)
	b.undo.OnClicked(func() { ctrl.Undo(); changed() })
	b.redo = pill.AddTool(icons.ContentRedo, "Redo (Ctrl+Shift+Z)", false)
	b.redo.OnClicked(func() { ctrl.Redo(); changed() })
	return b
}

// Sync checks the current tool and enables undo and redo as the history
// allows.
func (b *ToolButtons) Sync() {
	tool := b.ctrl.Tool()
	for t, btn := range b.tools {
		btn.SetChecked(t == tool)
	}
	h := b.ctrl.History()
	b.undo.SetEnabled(h.CanUndo())
	b.redo.SetEnabled(h.CanRedo())
}
