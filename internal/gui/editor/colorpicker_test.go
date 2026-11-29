package editor

import "testing"

// Hosts rebind the picker after every change it makes, so rebinding the
// same colour must not end a drag in progress.
func TestRebindingSameColourKeepsDrag(t *testing.T) {
	var m pickerModel
	fg := &SimpleColor{}
	if !m.bind(fg) {
		t.Fatal("first bind reported no change")
	}
	m.dragging = areaSV
	if m.bind(fg) {
		t.Fatal("rebinding the same colour reported a change")
	}
	if m.dragging != areaSV {
		t.Fatalf("drag ended on rebind: dragging=%v", m.dragging)
	}
	if !m.bind(&SimpleColor{}) {
		t.Fatal("binding another colour reported no change")
	}
	if m.dragging != areaNone {
		t.Fatalf("drag kept after binding another colour: dragging=%v", m.dragging)
	}
}

func TestRebindingControllerColourKeepsDrag(t *testing.T) {
	var m pickerModel
	c := newTestController()
	m.bind(controllerColor{c, targetForeground})
	m.dragging = areaHue
	if m.bind(controllerColor{c, targetForeground}) || m.dragging != areaHue {
		t.Fatal("rebinding the same controller colour ended the drag")
	}
	if !m.bind(controllerColor{c, targetBackground}) || m.dragging != areaNone {
		t.Fatal("switching to the background colour kept the drag")
	}
}
