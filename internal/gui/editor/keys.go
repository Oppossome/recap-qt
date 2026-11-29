package editor

import (
	"github.com/diamondburned/gotk4/pkg/gdk/v4"

	"github.com/Oppossome/goshot/internal/gui/ui"
)

// HandleKey applies an annotation shortcut. It reports the finishing
// action, if any, and whether the key was used. Esc first closes an open
// toolbar popover, then finishes text, cancels a drag or deselects; with
// nothing left to escape it cancels.
func HandleKey(k ui.Key, ctrl *Controller, tb *Toolbar) (Action, bool) {
	if k.Ctrl() {
		return handleShortcut(k, ctrl)
	}
	if !k.Plain() {
		return ActionNone, false
	}
	switch {
	case k.Val == gdk.KEY_Escape:
		if tb != nil && tb.ClosePopover() {
			return ActionNone, true
		}
		if !ctrl.Escape() {
			return ActionCancel, true
		}
		return ActionNone, true
	case k.IsEnter():
		return ActionCommit, true
	case k.Val == gdk.KEY_BackSpace || k.Val == gdk.KEY_Delete || k.Val == gdk.KEY_KP_Delete:
		ctrl.Delete()
		return ActionNone, true
	}
	if k.Shift() {
		return ActionNone, false
	}
	for _, t := range tools {
		if k.Val == t.keyval {
			ctrl.SetTool(t.tool)
			return ActionNone, true
		}
	}
	return ActionNone, false
}

// handleShortcut applies Ctrl shortcuts: undo/redo, pin and font size.
func handleShortcut(k ui.Key, ctrl *Controller) (Action, bool) {
	switch k.Val {
	case gdk.KEY_z:
		if k.Shift() {
			ctrl.Redo()
		} else {
			ctrl.Undo()
		}
	case gdk.KEY_y:
		ctrl.Redo()
	case gdk.KEY_p:
		return ActionPin, true
	case gdk.KEY_comma, gdk.KEY_less: // Shift+, types < on most layouts
		if !k.Shift() {
			return ActionNone, false
		}
		ctrl.StepFontSize(-1)
	case gdk.KEY_period, gdk.KEY_greater:
		if !k.Shift() {
			return ActionNone, false
		}
		ctrl.StepFontSize(1)
	default:
		return ActionNone, false
	}
	return ActionNone, true
}
