package placement

import (
	"errors"
	"fmt"
	"image"
	"math"
	"os"

	"gioui.org/app"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
)

// ErrCompositorPlaced means the platform does not let goshot position the
// window itself; the compositor (or the KWin script) decides.
var ErrCompositorPlaced = errors.New("window placement is controlled by the compositor")

// PlacePopup moves a popup window to the bottom-left of the monitor under
// the pointer and keeps it above other windows. scale converts the layout
// constants to device pixels.
func PlacePopup(ev app.ViewEvent, slot int, scale float32) error {
	return Place(ev, PopupPosition(slot, scale))
}

// Place moves a window to position on the monitor under the pointer and keeps
// it above other windows.
func Place(ev app.ViewEvent, position Position) error {
	switch e := ev.(type) {
	case app.X11ViewEvent:
		return placeX11(xproto.Window(e.Window), position)
	case app.WaylandViewEvent:
		return ErrCompositorPlaced
	default:
		return fmt.Errorf("unsupported view event %T", ev)
	}
}

func placeX11(win xproto.Window, position Position) error {
	conn, err := xgb.NewConn()
	if err != nil {
		return fmt.Errorf("connect to X server: %w", err)
	}
	defer conn.Close()
	if err := randr.Init(conn); err != nil {
		return fmt.Errorf("init RandR: %w", err)
	}
	root := xproto.Setup(conn).DefaultScreen(conn).Root

	ptr, err := xproto.QueryPointer(conn, root).Reply()
	if err != nil {
		return fmt.Errorf("query pointer: %w", err)
	}
	work, err := x11WorkArea(conn, root, image.Pt(int(ptr.RootX), int(ptr.RootY)))
	if err != nil {
		return err
	}
	geo, err := xproto.GetGeometry(conn, xproto.Drawable(win)).Reply()
	if err != nil {
		return fmt.Errorf("popup geometry: %w", err)
	}
	pos := position(work, image.Pt(int(geo.Width), int(geo.Height)))
	if err := xproto.ConfigureWindowChecked(conn, win, xproto.ConfigWindowX|xproto.ConfigWindowY,
		[]uint32{uint32(int32(pos.X)), uint32(int32(pos.Y))}).Check(); err != nil {
		return fmt.Errorf("move popup: %w", err)
	}
	return setAbove(conn, root, win)
}

// x11WorkArea intersects the monitor under p with _NET_WORKAREA (which
// excludes panels) when the window manager provides it.
func x11WorkArea(conn *xgb.Conn, root xproto.Window, p image.Point) (image.Rectangle, error) {
	mons, err := randr.GetMonitors(conn, root, true).Reply()
	if err != nil {
		return image.Rectangle{}, fmt.Errorf("randr GetMonitors: %w", err)
	}
	rects := make([]image.Rectangle, 0, len(mons.Monitors))
	for _, m := range mons.Monitors {
		rects = append(rects, image.Rect(int(m.X), int(m.Y), int(m.X)+int(m.Width), int(m.Y)+int(m.Height)))
	}
	monitor, ok := containingRect(rects, p)
	if !ok {
		return image.Rectangle{}, errors.New("no monitors reported by RandR")
	}
	atom, err := internAtom(conn, "_NET_WORKAREA")
	if err != nil {
		return image.Rectangle{}, err
	}
	prop, err := xproto.GetProperty(conn, false, root, atom, xproto.AtomCardinal, 0, 4).Reply()
	if err != nil || len(prop.Value) < 16 {
		return monitor, nil //nolint:nilerr // WM without _NET_WORKAREA: whole monitor is usable
	}
	v := func(i int) int { return int(int32(xgb.Get32(prop.Value[i*4:]))) }
	workarea := image.Rect(v(0), v(1), v(0)+v(2), v(1)+v(3))
	if r := monitor.Intersect(workarea); !r.Empty() {
		return r, nil
	}
	return monitor, nil
}

// setAbove asks the window manager to keep win above others (EWMH).
func setAbove(conn *xgb.Conn, root, win xproto.Window) error {
	state, err := internAtom(conn, "_NET_WM_STATE")
	if err != nil {
		return err
	}
	above, err := internAtom(conn, "_NET_WM_STATE_ABOVE")
	if err != nil {
		return err
	}
	const netWMStateAdd = 1
	msg := xproto.ClientMessageEvent{
		Format: 32,
		Window: win,
		Type:   state,
		Data:   xproto.ClientMessageDataUnionData32New([]uint32{netWMStateAdd, uint32(above), 0, 1, 0}),
	}
	mask := uint32(xproto.EventMaskSubstructureRedirect | xproto.EventMaskSubstructureNotify)
	if err := xproto.SendEventChecked(conn, false, root, mask, string(msg.Bytes())).Check(); err != nil {
		return fmt.Errorf("set _NET_WM_STATE_ABOVE: %w", err)
	}
	return nil
}

func internAtom(conn *xgb.Conn, name string) (xproto.Atom, error) {
	r, err := xproto.InternAtom(conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0, fmt.Errorf("intern atom %s: %w", name, err)
	}
	return r.Atom, nil
}

// PlacePin moves a pin window to position (global screen pixels) and keeps
// it above other windows. On Wayland the KWin script does this from the
// title, so it returns ErrCompositorPlaced.
func PlacePin(ev app.ViewEvent, position Position) error {
	return Place(ev, position)
}

// SetOpacity makes a window translucent (alpha 0–1). On KDE Wayland the
// KWin script applies the opacity in the pin's title, so it returns
// ErrCompositorPlaced; other Wayland compositors return ErrUnsupported.
func SetOpacity(ev app.ViewEvent, alpha float64) error {
	switch e := ev.(type) {
	case app.X11ViewEvent:
		return setOpacityX11(xproto.Window(e.Window), alpha)
	case app.WaylandViewEvent:
		if detectPlacement(os.Getenv) == placementKWinScript {
			return ErrCompositorPlaced
		}
		return fmt.Errorf("window opacity: %w", ErrUnsupported)
	default:
		return fmt.Errorf("unsupported view event %T", ev)
	}
}

func setOpacityX11(win xproto.Window, alpha float64) error {
	conn, err := xgb.NewConn()
	if err != nil {
		return fmt.Errorf("connect to X server: %w", err)
	}
	defer conn.Close()
	atom, err := internAtom(conn, "_NET_WM_WINDOW_OPACITY")
	if err != nil {
		return err
	}
	v := uint32(math.Round(math.Max(0, math.Min(1, alpha)) * math.MaxUint32))
	data := make([]byte, 4)
	xgb.Put32(data, v)
	if err := xproto.ChangePropertyChecked(conn, xproto.PropModeReplace, win, atom, xproto.AtomCardinal, 32, 1, data).Check(); err != nil {
		return fmt.Errorf("set _NET_WM_WINDOW_OPACITY: %w", err)
	}
	return nil
}

// MoveBy moves a window by d pixels. Gio moves undecorated windows itself
// on Wayland and Windows (system.ActionInputOp) but not on X11, so this is
// for X11; on Wayland it returns ErrCompositorPlaced.
func MoveBy(ev app.ViewEvent, d image.Point) error {
	e, ok := ev.(app.X11ViewEvent)
	if !ok {
		return ErrCompositorPlaced
	}
	win := xproto.Window(e.Window)
	conn, err := xgb.NewConn()
	if err != nil {
		return fmt.Errorf("connect to X server: %w", err)
	}
	defer conn.Close()
	root := xproto.Setup(conn).DefaultScreen(conn).Root
	pos, err := xproto.TranslateCoordinates(conn, win, root, 0, 0).Reply()
	if err != nil {
		return fmt.Errorf("window position: %w", err)
	}
	x, y := int32(pos.DstX)+int32(d.X), int32(pos.DstY)+int32(d.Y)
	if err := xproto.ConfigureWindowChecked(conn, win, xproto.ConfigWindowX|xproto.ConfigWindowY,
		[]uint32{uint32(x), uint32(y)}).Check(); err != nil {
		return fmt.Errorf("move window: %w", err)
	}
	return nil
}

// CanPlaceAt reports whether windows can be put at exact positions in this
// session: on X11 directly, on KDE Wayland through the KWin script (titles
// such as RecordingPartTitle). Other Wayland compositors place windows
// themselves.
func CanPlaceAt() bool {
	return detectPlacement(os.Getenv) != placementCompositor
}

// CanSetOpacity reports whether SetOpacity can work for this window: on
// X11 and on KDE Wayland (through the KWin script).
func CanSetOpacity(ev app.ViewEvent) bool {
	switch ev.(type) {
	case app.X11ViewEvent:
		return true
	case app.WaylandViewEvent:
		return detectPlacement(os.Getenv) == placementKWinScript
	default:
		return false
	}
}
