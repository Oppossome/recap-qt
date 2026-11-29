package kit

import (
	"fmt"

	qt "github.com/mappu/miqt/qt6"
)

// Swatch is one choice in a Swatches picker. Background is a stylesheet
// background, such as "#3b4252" or a qlineargradient(...).
type Swatch struct {
	Background, Tooltip string
}

// Swatches is a grid of swatch buttons where one is selected.
type Swatches struct {
	*qt.QWidget
	buttons  []*qt.QPushButton
	group    *qt.QButtonGroup
	onChange []func(int)
}

// NewSwatches returns a picker with columns swatches per line. round
// makes small circular dots (annotation colours) instead of squares
// (backgrounds).
func NewSwatches(items []Swatch, columns int, round bool) *Swatches {
	s := &Swatches{QWidget: qt.NewQWidget2()}
	grid := qt.NewQGridLayout(s.QWidget)
	grid.SetContentsMargins(0, 0, 0, 0)
	grid.SetSpacing(S2)
	group := qt.NewQButtonGroup2(s.QObject)
	group.SetExclusive(true)
	s.group = group
	name, size := "kitSwatch", 40
	if round {
		name, size = "kitDot", 22
	}
	for i, it := range items {
		b := qt.NewQPushButton2()
		Name(b.QObject, name)
		b.SetCheckable(true)
		b.SetFixedSize2(size, size)
		b.SetToolTip(it.Tooltip)
		// The button-wide min-height rule would otherwise override the size.
		radius := RadiusMd
		if round {
			radius = size / 2
		}
		b.SetStyleSheet(fmt.Sprintf("background: %s; border-radius: %dpx; min-width: %dpx; max-width: %dpx; min-height: %dpx; max-height: %dpx;",
			it.Background, radius, size-4, size-4, size-4, size-4))
		pointer(b.QWidget)
		group.AddButton2(b.QAbstractButton, i)
		grid.AddWidget4(b.QWidget, i/columns, i%columns, qt.AlignLeft)
		s.buttons = append(s.buttons, b)
	}
	group.OnIdClicked(func(id int) {
		for _, f := range s.onChange {
			f(id)
		}
	})
	return s
}

// Selected returns the selected swatch's index, or -1.
func (s *Swatches) Selected() int {
	for i, b := range s.buttons {
		if b.IsChecked() {
			return i
		}
	}
	return -1
}

// Select checks swatch i (-1 for none) without calling OnChange.
func (s *Swatches) Select(i int) {
	checkOnly(s.group, s.buttons, i)
}

// OnChange calls f with the index the user picked.
func (s *Swatches) OnChange(f func(int)) { s.onChange = append(s.onChange, f) }

// Button returns swatch i's button, for extra handling such as a custom
// colour entry.
func (s *Swatches) Button(i int) *qt.QPushButton { return s.buttons[i] }
