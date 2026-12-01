package editor

import (
	"fmt"
	"image/color"
	"strconv"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// StylePanel is the group of style controls that follows the tool or the
// selected shape: colour, width, fill and text size. The editor window
// shows it in its inspector and the capture overlay in a popup.
type StylePanel struct {
	*qt.QWidget
	ctrl     *Controller
	onChange func()
	dialogs  *qt.QWidget // parent of the colour dialog

	title    *qt.QLabel
	rows     map[string]*qt.QWidget
	colors   *kit.Swatches
	width    *kit.Segmented
	fill     *kit.Segmented
	fontSize *qt.QSpinBox
	syncing  bool
}

// NewStylePanel builds the panel for ctrl. onChange runs after the user
// changed a style; dialogs parents the custom colour dialog.
func NewStylePanel(ctrl *Controller, dialogs *qt.QWidget, onChange func()) *StylePanel {
	s := &StylePanel{QWidget: qt.NewQWidget2(), ctrl: ctrl, onChange: onChange, dialogs: dialogs, rows: map[string]*qt.QWidget{}}
	l := qt.NewQVBoxLayout(s.QWidget)
	l.SetContentsMargins(0, 0, 0, 0)
	l.SetSpacing(kit.S2)
	s.title = kit.GroupTitle("")
	l.AddWidget(s.title.QWidget)
	g := kit.NewGroup()
	l.AddWidget(g.QWidget)
	add := func(name string, w *qt.QWidget) {
		s.rows[name] = w
		g.Add(w)
	}

	add("empty", kit.Column("", nil, kit.Note("Click a shape to change it, or pick a tool.").QWidget))

	items := make([]kit.Swatch, len(Palette))
	for i, c := range Palette {
		items[i] = kit.Swatch{Background: ui.CSS(c), Tooltip: FormatHex(c)}
	}
	s.colors = kit.NewSwatches(items, len(items), true)
	s.colors.OnChange(func(i int) { s.change(func() { ctrl.SetForeground(Palette[i]) }) })
	custom := qt.NewQToolButton2()
	kit.Name(custom.QObject, "kitClear")
	custom.SetText("+")
	custom.SetToolTip("Custom colour…")
	custom.SetFixedSize2(24, 24)
	custom.OnClicked(s.pickColour)
	dots := qt.NewQWidget2()
	dl := qt.NewQHBoxLayout(dots)
	dl.SetContentsMargins(0, 0, 0, 0)
	dl.AddWidget(s.colors.QWidget)
	dl.AddWidget(custom.QWidget)
	dl.AddStretch()
	add("color", kit.Column("Colour", nil, dots))

	widths := make([]kit.Option, len(Widths))
	for i, w := range Widths {
		widths[i] = kit.Option{Value: strconv.FormatFloat(w, 'f', -1, 64), Label: []string{"S", "M", "L"}[i]}
	}
	s.width = kit.NewSegmented(widths, "")
	s.width.OnChange(func(v string) {
		w, _ := strconv.ParseFloat(v, 64)
		s.change(func() { ctrl.SetWidth(w) })
	})
	add("width", kit.NewRow("Width", "", s.width.QWidget).QWidget)

	s.fill = kit.NewSegmented([]kit.Option{{Value: "none", Label: "None"}, {Value: "soft", Label: "Soft"}, {Value: "solid", Label: "Solid"}}, "none")
	s.fill.OnChange(func(v string) { s.change(func() { ctrl.SetBackground(fillColor(v, ctrl.Foreground())) }) })
	add("fill", kit.NewRow("Fill", "", s.fill.QWidget).QWidget)

	s.fontSize = kit.NewSpin(int(FontSizes[0]), int(FontSizes[len(FontSizes)-1]), defaultFontSize, " px")
	s.fontSize.OnValueChanged(func(v int) { s.change(func() { ctrl.SetFontSize(float64(v)) }) })
	add("size", kit.NewRow("Text size", "", s.fontSize.QWidget).QWidget)

	add("fx", kit.Column("", nil, kit.Note("Drag over what to hide. It is applied to the saved image.").QWidget))
	return s
}

// change applies a user change unless Sync is updating the controls.
func (s *StylePanel) change(apply func()) {
	if s.syncing {
		return
	}
	apply()
	if s.onChange != nil {
		s.onChange()
	}
}

func (s *StylePanel) pickColour() {
	c := qt.QColorDialog_GetColor3(ui.QColor(s.ctrl.Foreground()), s.dialogs, "Annotation colour")
	if c.IsValid() {
		s.change(func() { s.ctrl.SetForeground(ui.NRGBA(c)) })
	}
}

// Sync shows the controls that apply to the tool or selected shape, with
// their current values.
func (s *StylePanel) Sync() {
	s.syncing = true
	defer func() { s.syncing = false }()
	c := s.ctrl
	tool := c.Tool()
	title := ToolName(tool)
	shape, selected := c.SelectedShape()
	if selected {
		title = fmt.Sprintf("%s (selected)", shapeName(shape))
	}
	s.title.SetText(title)
	fx := tool == ToolBlur || tool == ToolPixelate
	s.rows["empty"].SetVisible(tool == ToolSelect && !selected)
	s.rows["color"].SetVisible(c.ColorApplies())
	s.rows["width"].SetVisible(c.WidthApplies())
	s.rows["fill"].SetVisible(c.FillApplies())
	s.rows["size"].SetVisible(c.TextOptionsVisible())
	s.rows["fx"].SetVisible(fx && !selected)
	s.colors.Select(paletteIndex(c.Foreground()))
	s.width.SetValue(strconv.FormatFloat(c.Width(), 'f', -1, 64))
	s.fill.SetValue(fillChoice(c.Background()))
	s.fontSize.SetValue(int(c.FontSize()))
}

// fillChoice names the fill of a colour for the Fill control.
func fillChoice(c color.NRGBA) string {
	switch {
	case c.A == 0:
		return "none"
	case c.A < 0xff:
		return "soft"
	default:
		return "solid"
	}
}

// fillColor is the fill for choice in the current colour.
func fillColor(choice string, fg color.NRGBA) color.NRGBA {
	switch choice {
	case "soft":
		fg.A = 0x40
		return fg
	case "solid":
		fg.A = 0xff
		return fg
	default:
		return NoFill
	}
}

func paletteIndex(c color.NRGBA) int {
	for i, p := range Palette {
		if p == c {
			return i
		}
	}
	return -1
}
