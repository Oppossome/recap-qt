package kit

import (
	qt "github.com/mappu/miqt/qt6"
)

// Row is one setting: a title and optional subtitle on the left, a control
// on the right. An error replaces nothing; it shows below the subtitle.
type Row struct {
	*qt.QWidget
	layout   *qt.QHBoxLayout
	title    *qt.QLabel
	subtitle *qt.QLabel
	err      *qt.QLabel
}

// NewRow returns a row with the control (nil for none) on the right.
func NewRow(title, subtitle string, control *qt.QWidget) *Row {
	r := &Row{QWidget: qt.NewQWidget2()}
	r.SetMinimumHeight(RowHeight)
	r.layout = hbox(r.QWidget, 0, S4)
	r.layout.SetContentsMargins(S4, S2, S4, S2)

	text := qt.NewQWidget2()
	tl := vbox(text, 1)
	r.title = label(title, "")
	r.title.SetWordWrap(true)
	r.subtitle = label(subtitle, "kitSubtitle")
	r.subtitle.SetWordWrap(true)
	r.subtitle.SetVisible(subtitle != "")
	r.err = label("", "kitError")
	r.err.SetWordWrap(true)
	r.err.SetVisible(false)
	tl.AddWidget(r.title.QWidget)
	tl.AddWidget(r.subtitle.QWidget)
	tl.AddWidget(r.err.QWidget)
	r.layout.AddWidget2(text, 1)
	if control != nil {
		r.layout.AddWidget(control)
	}
	return r
}

// SetSubtitle changes the muted line under the title; empty hides it.
func (r *Row) SetSubtitle(text string) {
	r.subtitle.SetText(text)
	r.subtitle.SetVisible(text != "")
}

// SetError shows msg under the row's text, or hides it when msg is empty.
func (r *Row) SetError(msg string) {
	r.err.SetText(msg)
	r.err.SetVisible(msg != "")
}

// Error returns the error shown on the row.
func (r *Row) Error() string { return r.err.Text() }

// SetIndent indents the row under the one above it, for dependent rows.
func (r *Row) SetIndent(on bool) {
	left := S4
	if on {
		left = 40
	}
	r.layout.SetContentsMargins(left, S2, S4, S2)
}

// SetDimmed greys the row out and disables its control.
func (r *Row) SetDimmed(on bool) { r.SetEnabled(!on) }

// Column is a row whose control sits below its heading, for sliders,
// swatches and other wide controls. trailing (nil for none) sits at the
// right of the heading, such as a value pill.
func Column(title string, trailing, body *qt.QWidget) *qt.QWidget {
	w := qt.NewQWidget2()
	l := vbox(w, S2)
	l.SetContentsMargins(S4, S3, S4, S3)
	if title != "" || trailing != nil {
		head := qt.NewQWidget2()
		hl := hbox(head, 0, S2)
		hl.AddWidget2(label(title, "").QWidget, 1)
		if trailing != nil {
			hl.AddWidget(trailing)
		}
		l.AddWidget(head)
	}
	l.AddWidget(body)
	return w
}
