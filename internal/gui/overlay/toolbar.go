package overlay

import (
	"image"
	"image/color"

	qt "github.com/mappu/miqt/qt6"
	"golang.org/x/exp/shiny/materialdesign/icons"

	"github.com/Oppossome/goshot/internal/gui/editor"
	"github.com/Oppossome/goshot/internal/gui/kit"
	"github.com/Oppossome/goshot/internal/gui/ui"
)

// annotToolbar is the tool pill shown by the selection while annotating:
// the tools, a style button that opens the style panel, undo and redo, and
// Pin, Cancel and Done.
type annotToolbar struct {
	pill     *kit.ToolPill
	ctrl     *editor.Controller
	tools    *editor.ToolButtons
	styleBtn *qt.QToolButton
	popup    *qt.QFrame
	panel    *editor.StylePanel
	// shownStyle is the colour the style button shows.
	shownStyle color.NRGBA
}

// newAnnotToolbar builds the toolbar inside parent. act receives Pin,
// Cancel and Done; changed runs after any other change.
func newAnnotToolbar(parent *qt.QWidget, ctrl *editor.Controller, act func(editor.Action), changed func()) *annotToolbar {
	t := &annotToolbar{pill: kit.NewToolPill(), ctrl: ctrl}
	t.pill.SetParent(parent)
	ui.SetCursor(t.pill.QWidget, qt.ArrowCursor)
	t.tools = editor.AddToolButtons(t.pill, ctrl, changed)
	t.styleBtn = t.pill.AddTool(icons.ImagePalette, "Colour and style", false)
	t.styleBtn.OnClicked(func() {
		t.popup.SetVisible(!t.popup.IsVisible())
		changed()
	})
	t.pill.AddSeparator()
	t.pill.AddTool(icons.MapsPlace, "Pin (Ctrl+P)", false).OnClicked(func() { act(editor.ActionPin) })
	t.pill.AddTool(icons.NavigationClose, "Cancel (Esc)", false).OnClicked(func() { act(editor.ActionCancel) })
	done := t.pill.AddTool(icons.ActionDone, "Done (Enter)", false)
	done.OnClicked(func() { act(editor.ActionCommit) })
	kit.Name(done.QObject, "kitPlay")

	t.popup = qt.NewQFrame(parent)
	kit.Name(t.popup.QObject, "kitMenu")
	pl := qt.NewQVBoxLayout(t.popup.QWidget)
	pl.SetContentsMargins(kit.S3, kit.S3, kit.S3, kit.S3)
	t.panel = editor.NewStylePanel(ctrl, parent, changed)
	pl.AddWidget(t.panel.QWidget)
	t.popup.SetFixedWidth(300)
	t.popup.SetVisible(false)
	// Presses inside the popup must not reach the canvas.
	t.popup.OnMousePressEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) {})
	return t
}

// PopupOpen reports whether the style panel is showing.
func (t *annotToolbar) PopupOpen() bool { return t.popup.IsVisible() }

// ClosePopup hides the style panel; it reports whether it was open.
func (t *annotToolbar) ClosePopup() bool {
	if !t.popup.IsVisible() {
		return false
	}
	t.popup.SetVisible(false)
	return true
}

// Sync shows the controller's state on the buttons and the panel.
func (t *annotToolbar) Sync() {
	t.tools.Sync()
	if fg := t.ctrl.Foreground(); fg != t.shownStyle {
		t.shownStyle = fg
		t.styleBtn.SetIcon(colourDot(fg))
	}
	t.panel.Sync()
	t.popup.AdjustSize()
}

// Size is the toolbar's size.
func (t *annotToolbar) Size() image.Point {
	t.pill.AdjustSize()
	return image.Pt(t.pill.Width(), t.pill.Height())
}

// Place moves the toolbar to at and the style panel next to it, below the
// toolbar or above it when there is no room below in a window of size win.
func (t *annotToolbar) Place(at, win image.Point) {
	t.pill.Move(at.X, at.Y)
	t.pill.Raise()
	if !t.popup.IsVisible() {
		return
	}
	size := t.Size()
	t.popup.AdjustSize()
	pw, ph := t.popup.Width(), t.popup.Height()
	x := max(0, min(at.X+size.X-pw, win.X-pw))
	y := at.Y + size.Y + kit.S2
	if y+ph > win.Y {
		y = max(0, at.Y-kit.S2-ph)
	}
	t.popup.Move(x, y)
	t.popup.Raise()
}

// colourDot is an icon of a filled circle in c with a white ring, for the
// style button.
func colourDot(c color.NRGBA) *qt.QIcon {
	const px = 32
	pm := qt.NewQPixmap2(px, px)
	defer pm.Delete()
	pm.FillWithFillColor(ui.QColor(color.NRGBA{}))
	p := qt.NewQPainter2(pm.QPaintDevice)
	p.SetRenderHint(qt.QPainter__Antialiasing)
	ui.FillCircle(p, px/2, px/2, px/2-2, ui.White)
	ui.FillCircle(p, px/2, px/2, px/2-4, c)
	p.End()
	p.Delete()
	pm.SetDevicePixelRatio(2)
	icon := qt.NewQIcon2(pm)
	icon.GoGC()
	return icon
}
