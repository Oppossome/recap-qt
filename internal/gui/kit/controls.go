package kit

import (
	"image"

	"golang.org/x/exp/shiny/materialdesign/icons"

	qt "github.com/mappu/miqt/qt6"

	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// Switch is the on/off control for every boolean setting.
type Switch struct {
	*qt.QAbstractButton
}

// NewSwitch returns a switch in the given state.
func NewSwitch(on bool) *Switch {
	s := &Switch{QAbstractButton: qt.NewQAbstractButton2()}
	s.SetCheckable(true)
	s.SetChecked(on)
	s.SetFixedSize2(40, 22)
	s.SetFocusPolicy(qt.TabFocus)
	pointer(s.QWidget)
	// paintEvent is pure virtual in QAbstractButton, so there is no super.
	s.OnPaintEvent(func(_ *qt.QPaintEvent) { s.paint() })
	return s
}

func (s *Switch) paint() {
	p := ui.NewPainter(s.QWidget)
	defer p.End()
	pal := ui.Colors()
	track := ui.WithAlpha(pal.Fg, 0.22)
	if s.IsChecked() {
		track = pal.Accent
	}
	if !s.IsEnabled() {
		p.SetOpacity(0.45)
	}
	ui.FillRRect(p, image.Rect(0, 0, 40, 22), 11, track)
	if s.HasFocus() {
		ui.StrokeRRect(p, image.Rect(0, 0, 40, 22), 11, pal.Fg)
	}
	x := 11.0
	if s.IsChecked() {
		x = 29
	}
	ui.FillCircle(p, x, 11, 8, ui.White)
}

// Option is one choice of a Segmented control.
type Option struct {
	Value, Label string
}

// Segmented picks one of a few options; it replaces radio rows.
type Segmented struct {
	*qt.QFrame
	options  []Option
	buttons  []*qt.QPushButton
	group    *qt.QButtonGroup
	onChange []func(string)
}

// NewSegmented returns a segmented control with value selected.
func NewSegmented(options []Option, value string) *Segmented {
	s := &Segmented{QFrame: qt.NewQFrame2(), options: options}
	Name(s.QObject, "kitSeg")
	l := hbox(s.QWidget, 2, 2)
	group := qt.NewQButtonGroup2(s.QObject)
	group.SetExclusive(true)
	s.group = group
	for i, o := range options {
		b := qt.NewQPushButton3(o.Label)
		b.SetCheckable(true)
		b.SetChecked(o.Value == value)
		pointer(b.QWidget)
		group.AddButton2(b.QAbstractButton, i)
		l.AddWidget(b.QWidget)
		s.buttons = append(s.buttons, b)
	}
	group.OnIdClicked(func(id int) {
		for _, f := range s.onChange {
			f(s.options[id].Value)
		}
	})
	return s
}

// Value returns the selected option's value, or "" when none is selected.
func (s *Segmented) Value() string {
	for i, b := range s.buttons {
		if b.IsChecked() {
			return s.options[i].Value
		}
	}
	return ""
}

// SetValue selects the option with value v without calling OnChange.
func (s *Segmented) SetValue(v string) {
	selected := -1
	for i, o := range s.options {
		if o.Value == v {
			selected = i
		}
	}
	checkOnly(s.group, s.buttons, selected)
}

// OnChange calls f with the new value when the user picks an option.
func (s *Segmented) OnChange(f func(string)) { s.onChange = append(s.onChange, f) }

// Stretch makes the buttons share the control's full width.
func (s *Segmented) Stretch() {
	for _, b := range s.buttons {
		b.SetSizePolicy2(qt.QSizePolicy__Expanding, qt.QSizePolicy__Fixed)
	}
}

// NewSpin returns a number field from lo to hi with a unit suffix such as
// " s" or " px".
func NewSpin(lo, hi, value int, suffix string) *qt.QSpinBox {
	s := qt.NewQSpinBox2()
	s.SetRange(lo, hi)
	s.SetValue(value)
	s.SetSuffix(suffix)
	s.SetFixedWidth(96)
	return s
}

// SliderRow is a slider under a heading, with its value in a pill.
type SliderRow struct {
	*qt.QWidget
	Slider *qt.QSlider
	value  *qt.QLabel
	format func(int) string
}

// NewSliderRow returns a slider from lo to hi showing format(value).
func NewSliderRow(title string, lo, hi, value int, format func(int) string) *SliderRow {
	r := &SliderRow{Slider: qt.NewQSlider3(qt.Horizontal), format: format}
	r.Slider.SetRange(lo, hi)
	r.Slider.SetValue(value)
	pointer(r.Slider.QWidget)
	r.value = label(format(value), "kitValue")
	r.QWidget = Column(title, r.value.QWidget, r.Slider.QWidget)
	r.Slider.OnValueChanged(func(v int) { r.value.SetText(r.format(v)) })
	return r
}

// Value returns the slider's value.
func (r *SliderRow) Value() int { return r.Slider.Value() }

// SetValue moves the slider.
func (r *SliderRow) SetValue(v int) { r.Slider.SetValue(v) }

// OnChange calls f whenever the value changes.
func (r *SliderRow) OnChange(f func(int)) { r.Slider.OnValueChanged(f) }

// PrimaryButton returns the accent-filled button for a window's main action.
func PrimaryButton(text string) *qt.QPushButton {
	b := qt.NewQPushButton3(text)
	Name(b.QObject, "kitPrimary")
	b.SetDefault(true)
	return b
}

// Button returns a plain button.
func Button(text string) *qt.QPushButton { return qt.NewQPushButton3(text) }

// LinkButton returns a borderless button that reads as an accent link,
// for a secondary action inside a line of text such as Retry.
func LinkButton(text string) *qt.QPushButton {
	b := qt.NewQPushButton3(text)
	Name(b.QObject, "kitLink")
	b.SetFocusPolicy(qt.NoFocus)
	pointer(b.QWidget)
	return b
}

// CloseButton returns a small round ✕ button for closing a floating panel.
func CloseButton(size int, tooltip string) *qt.QToolButton {
	b := qt.NewQToolButton2()
	Name(b.QObject, "kitClose")
	b.SetIcon(ui.Icon(icons.NavigationClose, size/2, ui.Colors().Fg))
	b.SetToolTip(tooltip)
	b.SetFixedSize2(size, size)
	b.SetFocusPolicy(qt.NoFocus)
	pointer(b.QWidget)
	return b
}
