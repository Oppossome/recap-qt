package history

import (
	qt "github.com/mappu/miqt/qt6"

	hist "github.com/Oppossome/recap-qt/internal/history"
)

// dragPixmapDp is the width of the picture that follows the pointer.
const dragPixmapDp = 160

// dragFile is the file a drag carries: the saved file while it exists,
// or the entry written out under a friendly name.
func (o *overlay) dragFile(e hist.Entry) (string, error) {
	if openableFile(e.Saved) {
		return e.Saved, nil
	}
	return o.actions.DragFile(e)
}

// startDrag drags e out as a file, the way a file manager does. While the
// drag runs the sheet slides down until only its header shows, the scrim
// goes and the window lets input through everywhere else, so the windows
// behind it can take the drop. A drop closes the overlay; a cancelled
// drag brings the sheet back.
func (o *overlay) startDrag(e hist.Entry) {
	if o.closing || o.dragging {
		return
	}
	o.menu.Close()
	path, err := o.dragFile(e)
	if err != nil {
		o.fail("drag the file", err)
		return
	}
	mime := qt.NewQMimeData()
	mime.SetUrls([]qt.QUrl{*qt.QUrl_FromLocalFile(path)})
	drag := qt.NewQDrag(o.win.QObject)
	drag.SetMimeData(mime)
	dpr := o.win.DevicePixelRatioF()
	pixmap := qt.QPixmap_FromImage(o.thumb(e).ScaledToWidth2(int(dragPixmapDp*dpr), qt.SmoothTransformation))
	pixmap.SetDevicePixelRatio(dpr)
	drag.SetPixmap(pixmap)
	drag.SetHotSpot(qt.NewQPoint2(dragPixmapDp/2, int(float64(pixmap.Height())/dpr/2)))

	o.dragging = true
	// The mask goes on once the slide is over: a widget mask also clips
	// painting, so set earlier it would freeze the scrim and leave a trail
	// of the sheet behind as it slides.
	o.animate(statePeek, o.passInputBelowPeek)
	action := drag.Exec2(qt.CopyAction, qt.CopyAction)
	o.dragging = false
	if o.closing {
		return
	}
	o.win.ClearMask()
	if action != qt.IgnoreAction {
		o.finish(Result{})
		return
	}
	o.animate(stateOpen, nil)
}

// passInputBelowPeek limits the window's input to where the sheet peeks
// out at the bottom, so pointer events and drops elsewhere reach the
// windows behind (on Wayland this sets the surface's input region).
func (o *overlay) passInputBelowPeek() {
	r := o.sheetRect()
	h := o.win.Height()
	region := qt.NewQRegion2(r.Min.X, h-peekDp, r.Dx(), peekDp)
	defer region.Delete()
	o.win.SetMaskWithMask(region)
}
