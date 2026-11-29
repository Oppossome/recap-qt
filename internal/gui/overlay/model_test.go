package overlay

import (
	"image"
	"testing"
)

var screen = image.Rect(0, 0, 1000, 800)

func TestDragSelectsInclusiveArea(t *testing.T) {
	m := NewModel(screen, nil)
	m.Press(image.Pt(110, 120))
	m.Drag(image.Pt(50, 60)) // dragging up-left must normalize
	if r, isDrag, ok := m.Highlight(); !ok || !isDrag || r != image.Rect(50, 60, 111, 121) {
		t.Fatalf("highlight = %v drag=%v ok=%v", r, isDrag, ok)
	}
	if !m.Release(image.Pt(50, 60)) {
		t.Fatal("release should select")
	}
	if r, done := m.Done(); !done || r != image.Rect(50, 60, 111, 121) {
		t.Fatalf("result = %v, %v", r, done)
	}
}

func TestDragIsClampedToBounds(t *testing.T) {
	m := NewModel(screen, nil)
	m.Press(image.Pt(900, 700))
	m.Release(image.Pt(5000, 5000))
	if r, _ := m.Done(); r != image.Rect(900, 700, 1000, 800) {
		t.Fatalf("result = %v", r)
	}
}

func TestClickSelectsTopmostWindowUnderCursor(t *testing.T) {
	top := image.Rect(100, 100, 300, 300)
	below := image.Rect(0, 0, 500, 500)
	m := NewModel(screen, []image.Rectangle{top, below})

	m.Move(image.Pt(150, 150))
	if r, isDrag, ok := m.Highlight(); !ok || isDrag || r != top {
		t.Fatalf("hover highlight = %v %v %v", r, isDrag, ok)
	}
	m.Press(image.Pt(150, 150))
	m.Drag(image.Pt(151, 151)) // jitter below drag threshold
	if !m.Release(image.Pt(151, 151)) {
		t.Fatal("click on window should select it")
	}
	if r, _ := m.Done(); r != top {
		t.Fatalf("result = %v", r)
	}
}

func TestClickOutsideWindowsSelectsNothing(t *testing.T) {
	m := NewModel(screen, []image.Rectangle{image.Rect(0, 0, 10, 10)})
	m.Press(image.Pt(500, 500))
	if m.Release(image.Pt(500, 500)) {
		t.Fatal("click on empty space should not select")
	}
	if _, done := m.Done(); done {
		t.Fatal("should not be done")
	}
}

func TestWindowsAreClippedAndOffscreenDropped(t *testing.T) {
	m := NewModel(screen, []image.Rectangle{image.Rect(-50, -50, 50, 50), image.Rect(2000, 0, 2100, 10)})
	if len(m.windows) != 1 || m.windows[0] != image.Rect(0, 0, 50, 50) {
		t.Fatalf("windows = %v", m.windows)
	}
}

func TestConfirm(t *testing.T) {
	win := image.Rect(10, 10, 20, 20)
	m := NewModel(screen, []image.Rectangle{win})
	m.Confirm()
	if r, _ := m.Done(); r != screen {
		t.Fatalf("confirm without cursor = %v, want full screen", r)
	}

	m = NewModel(screen, []image.Rectangle{win})
	m.Move(image.Pt(15, 15))
	m.Confirm()
	if r, _ := m.Done(); r != win {
		t.Fatalf("confirm over window = %v", r)
	}
}

func TestReleaseWithoutPressIsIgnored(t *testing.T) {
	m := NewModel(screen, nil)
	if m.Release(image.Pt(1, 1)) {
		t.Fatal("unexpected selection")
	}
}
