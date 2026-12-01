package history

import (
	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// keyAction is what a key press does in the overlay.
type keyAction int

const (
	keyNone keyAction = iota
	keyClose
	keyLeft
	keyRight
	keyUp
	keyDown
	keyCopyClose // Enter: copy the selection and close
	keyCopy
	keySave
	keyEdit
	keyTrim
	keyGIF
	keyForget
	keyMenu
)

// overlayKey maps a key press to an action.
func overlayKey(k ui.Key) keyAction {
	if k.Plain() {
		switch {
		case k.Code == qt.Key_Escape:
			return keyClose
		case k.Code == qt.Key_Left:
			return keyLeft
		case k.Code == qt.Key_Right:
			return keyRight
		case k.Code == qt.Key_Up:
			return keyUp
		case k.Code == qt.Key_Down:
			return keyDown
		case k.IsEnter():
			return keyCopyClose
		case k.Code == qt.Key_Delete:
			return keyForget
		case k.Code == qt.Key_Menu, k.Code == qt.Key_F10 && k.Shift():
			return keyMenu
		}
		return keyNone
	}
	if !k.Ctrl() || k.Shift() || k.Mods&qt.AltModifier != 0 {
		return keyNone
	}
	switch k.Code {
	case qt.Key_C:
		return keyCopy
	case qt.Key_S:
		return keySave
	case qt.Key_E:
		return keyEdit
	case qt.Key_T:
		return keyTrim
	case qt.Key_G:
		return keyGIF
	default:
		return keyNone
	}
}
