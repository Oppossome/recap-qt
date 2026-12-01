package kit

import (
	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// Toast is a short message shown over a window, then hidden.
type Toast struct {
	*qt.QLabel
	bottom int
	stop   func()
}

// NewToast returns a hidden toast centred bottom margin pixels above the
// bottom of parent.
func NewToast(parent *qt.QWidget, bottom int) *Toast {
	t := &Toast{QLabel: Badge(""), bottom: bottom}
	t.SetParent(parent)
	t.SetVisible(false)
	return t
}

// Show displays msg for two seconds. It must be called on the main thread.
func (t *Toast) Show(msg string) {
	if t.stop != nil {
		t.stop()
	}
	t.SetText(msg)
	t.AdjustSize()
	parent := t.ParentWidget()
	t.Move((parent.Width()-t.Width())/2, parent.Height()-t.bottom-t.Height())
	t.SetVisible(true)
	t.Raise()
	t.stop = ui.Every(2000, func() bool {
		t.SetVisible(false)
		t.stop = nil
		return false
	})
}
