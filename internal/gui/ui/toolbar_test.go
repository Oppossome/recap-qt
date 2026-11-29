package ui

import (
	"image"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"
	"gioui.org/widget"
	"golang.org/x/exp/shiny/materialdesign/icons"
)

func testContext(ops *op.Ops) layout.Context {
	return layout.Context{
		Ops:         ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Constraints{Max: image.Pt(1000, 1000)},
	}
}

func TestIconButtonSize(t *testing.T) {
	ic, err := widget.NewIcon(icons.NavigationClose)
	if err != nil {
		t.Fatal(err)
	}
	for _, style := range []IconButtonStyle{
		{Enabled: true},
		{Enabled: false},
		{Active: true, Enabled: true},
	} {
		var ops op.Ops
		var btn widget.Clickable
		got := IconButton(testContext(&ops), &btn, ic, style).Size
		want := image.Pt(ButtonDp+buttonGapDp, ButtonDp)
		if got != want {
			t.Errorf("IconButton(%+v) size = %v, want %v", style, got, want)
		}
	}
}

func TestSeparatorSize(t *testing.T) {
	var ops op.Ops
	got := Separator(testContext(&ops)).Size
	want := image.Pt(1+2*separatorGapDp, separatorDp)
	if got != want {
		t.Errorf("Separator size = %v, want %v", got, want)
	}
}
