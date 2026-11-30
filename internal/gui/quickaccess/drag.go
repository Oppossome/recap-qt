package quickaccess

import (
	"math"

	qt "github.com/mappu/miqt/qt6"
)

// dragPixmapDp is the width of the picture that follows the pointer.
const dragPixmapDp = 160

// dragOut lets the user drag the card into another program. The drag
// carries the file only, as a copy, the way a file manager does, so every
// program receives it as if it came from a folder.
func (p *popup) dragOut() {
	p.win.OnMousePressEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if ev.Button() == qt.LeftButton && !p.busy {
			p.pressAt = ev.Position()
		}
	})
	p.win.OnMouseMoveEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if p.pressAt == nil {
			return
		}
		pos := ev.Position()
		if math.Hypot(pos.X()-p.pressAt.X(), pos.Y()-p.pressAt.Y()) < float64(qt.QApplication_StartDragDistance()) {
			return
		}
		p.pressAt = nil
		p.startDrag()
	})
	p.win.OnMouseReleaseEvent(func(_ func(*qt.QMouseEvent), _ *qt.QMouseEvent) { p.pressAt = nil })
}

// dragCursor is the open hand over a card that can be dragged.
func (p *popup) dragCursor() qt.CursorShape {
	if p.busy {
		return qt.ArrowCursor
	}
	return qt.OpenHandCursor
}

// dragFile is the file the drag carries: the saved file, or the unsaved
// capture written out once for dragging.
func (p *popup) dragFile() (string, error) {
	if p.savedPath != "" {
		return p.savedPath, nil
	}
	if p.dragPath != "" {
		return p.dragPath, nil
	}
	if p.actions.DragFile == nil {
		return "", errNoDragFile
	}
	path, err := p.actions.DragFile()
	if err != nil {
		return "", err
	}
	p.dragPath = path
	return path, nil
}

// startDrag runs the drag. A drop that a program accepted counts as done
// and closes the popup; a cancelled drag leaves it as it was.
func (p *popup) startDrag() {
	path, err := p.dragFile()
	if err != nil {
		p.fail("drag the file", err, nil)
		return
	}
	mime := qt.NewQMimeData()
	mime.SetUrls([]qt.QUrl{*qt.QUrl_FromLocalFile(path)})
	drag := qt.NewQDrag(p.win.QObject)
	drag.SetMimeData(mime)
	dpr := p.win.DevicePixelRatioF()
	w := int(dragPixmapDp * dpr)
	pixmap := qt.QPixmap_FromImage(p.thumb.ScaledToWidth2(w, qt.SmoothTransformation))
	pixmap.SetDevicePixelRatio(dpr)
	drag.SetPixmap(pixmap)
	drag.SetHotSpot(qt.NewQPoint2(dragPixmapDp/2, int(float64(pixmap.Height())/dpr/2)))

	p.dragging = true
	p.sync()
	action := drag.Exec2(qt.CopyAction, qt.CopyAction)
	p.dragging = false
	if p.closed() {
		return
	}
	if action != qt.IgnoreAction {
		p.win.Close()
		return
	}
	p.sync()
}
