package editor

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"log/slog"
	"math"

	qt "github.com/mappu/miqt/qt6"
	xdraw "golang.org/x/image/draw"

	"github.com/Oppossome/recap-qt/internal/annotate"
	"github.com/Oppossome/recap-qt/internal/annotate/render"
	"github.com/Oppossome/recap-qt/internal/beautify"
	"github.com/Oppossome/recap-qt/internal/gui/kit"
	"github.com/Oppossome/recap-qt/internal/gui/ui"
)

// EditorTitle identifies the editor window.
const EditorTitle = "Edit screenshot"

// Slider ranges, in full-size pixels, and preview metrics.
const (
	maxPaddingUI = 256
	maxRadiusUI  = 64
	maxShadowUI  = 96
	// previewMax is the longest side of the downscaled preview source.
	previewMax = 1400
	// The preview keeps clear of the tool pill above it and the size
	// badge below it.
	stageSide   = 40
	stageTop    = 64
	stageBottom = 52
	panelWidth  = 300
)

// Input is what the editor opens with.
type Input struct {
	Image *image.RGBA
	// Style is the Beautify style to start from; Beautify whether the
	// Beautify switch starts on.
	Style    beautify.Style
	Beautify bool
	// Shapes are annotations already drawn on Image (in its pixels), for
	// example in place during capture. Image must not have them rendered;
	// they stay editable.
	Shapes annotate.State
}

// Output is the editor's result.
type Output struct {
	// Image is the annotated screenshot, framed when Beautify was on.
	Image *image.RGBA
	// Style and Beautify are the Beautify settings the user left, to
	// remember for next time.
	Style    beautify.Style
	Beautify bool
}

// ShowWindow opens the screenshot editor and blocks until it closes. ok is
// true when the user pressed Done.
func ShowWindow(ctx context.Context, in Input) (Output, bool, error) {
	if in.Image == nil || in.Image.Rect.Empty() {
		return Output{}, false, errors.New("editor: no image")
	}
	if err := in.Style.Validate(); err != nil {
		return Output{}, false, fmt.Errorf("editor: starting style: %w", err)
	}
	e := newEditState(in)
	ui.Invoke(e.build)
	e.win.Wait(ctx)
	if e.result == nil {
		return Output{}, false, nil
	}
	return Output{Image: e.result, Style: e.style, Beautify: e.beautifyOn}, true, nil
}

// editState is the editor's model. Only the main thread touches it.
type editState struct {
	img        *image.RGBA
	ctrl       *Controller
	style      beautify.Style
	beautifyOn bool
	maxRadius  int
	result     *image.RGBA

	// The preview renders the annotations at full size, downscales the
	// result and frames it, each step only when its inputs changed.
	smallScale   float64
	annotatedRev int
	small        *image.RGBA
	framedKey    framedKey
	framed       *qt.QImage
	framedSize   image.Point
	imageAt      image.Point // where the screenshot sits in framed

	win *ui.Window
	ui  editWidgets
}

// framedKey identifies a framed preview.
type framedKey struct {
	rev   int
	on    bool
	style string
}

// editWidgets are the window's widgets, nil until build.
type editWidgets struct {
	stage     *qt.QWidget
	text      *TextInput
	tools     *ToolButtons
	size      *qt.QLabel
	style     *StylePanel
	bfySwitch *kit.Switch
	bfyBody   *qt.QWidget
	offNote   *qt.QLabel
	bgSwatch  *kit.Swatches
	angle     *kit.SliderRow
	padding   *kit.SliderRow
	radius    *kit.SliderRow
	shadow    *kit.SliderRow
	aspect    *kit.Segmented
	footNote  *qt.QLabel
	syncing   bool
}

func newEditState(in Input) *editState {
	e := &editState{
		img:          in.Image,
		ctrl:         NewController(),
		style:        in.Style,
		beautifyOn:   in.Beautify,
		maxRadius:    min(maxRadiusUI, min(in.Image.Rect.Dx(), in.Image.Rect.Dy())/2),
		annotatedRev: -1,
	}
	e.style.CornerRadius = min(e.style.CornerRadius, e.maxRadius)
	// Earlier annotations are the starting document, not an undo step.
	e.ctrl.History().Amend(in.Shapes)
	b := in.Image.Rect
	e.smallScale = math.Min(1, float64(previewMax)/float64(max(b.Dx(), b.Dy())))
	return e
}

// --- Preview ----------------------------------------------------------------

// refreshPreview brings the annotated, downscaled and framed preview up to
// date with the document and the style.
func (e *editState) refreshPreview() {
	rev := e.ctrl.Revision()
	if rev != e.annotatedRev || e.small == nil {
		st, hide := e.ctrl.Preview()
		full, err := render.Render(e.img, st, render.Options{Hide: hide})
		if err != nil {
			slog.Error("render annotations", "err", err)
			return
		}
		e.small = downscale(full, e.smallScale)
		e.annotatedRev = rev
	}
	key := framedKey{rev: rev, on: e.beautifyOn, style: styleKey(e.style)}
	if e.framed != nil && key == e.framedKey {
		return
	}
	out, at := e.small, image.Point{}
	if e.beautifyOn {
		s := e.previewStyle()
		framed, err := beautify.Apply(e.small, s)
		if err != nil {
			slog.Error("beautify preview", "err", err)
		} else {
			out = framed
			_, at = beautify.Layout(e.small.Rect.Size(), s.Padding, s.Aspect)
		}
	}
	e.framed, e.framedSize, e.imageAt, e.framedKey = ui.QImage(out), out.Rect.Size(), at, key
}

// previewStyle is the style scaled to the downscaled preview source.
func (e *editState) previewStyle() beautify.Style {
	s := e.style.Scaled(e.smallScale)
	s.CornerRadius = min(s.CornerRadius, min(e.small.Rect.Dx(), e.small.Rect.Dy())/2)
	return s
}

// downscale returns img scaled by f (at most 1).
func downscale(img *image.RGBA, f float64) *image.RGBA {
	if f >= 1 {
		return img
	}
	b := img.Rect
	w, h := max(1, int(float64(b.Dx())*f+0.5)), max(1, int(float64(b.Dy())*f+0.5))
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	xdraw.ApproxBiLinear.Scale(dst, dst.Rect, img, b, xdraw.Src, nil)
	return dst
}

func styleKey(s beautify.Style) string {
	return fmt.Sprintf("%s|%d|%d|%+v|%s", s.Background, s.Padding, s.CornerRadius, s.Shadow, s.Aspect)
}

// layout is where the framed preview sits on a stage of size, and the
// viewport mapping full-size image pixels to stage pixels.
func (e *editState) layout(size image.Point) (dst image.Rectangle, vp Viewport) {
	area := image.Rect(stageSide, stageTop, size.X-stageSide, size.Y-stageBottom)
	fs := e.framedSize
	if fs.X == 0 || fs.Y == 0 || area.Empty() {
		return image.Rectangle{}, Viewport{Scale: 1}
	}
	k := math.Min(1/e.smallScale, math.Min(float64(area.Dx())/float64(fs.X), float64(area.Dy())/float64(fs.Y)))
	w, h := int(float64(fs.X)*k), int(float64(fs.Y)*k)
	x, y := area.Min.X+(area.Dx()-w)/2, area.Min.Y+(area.Dy()-h)/2
	dst = image.Rect(x, y, x+w, y+h)
	vp = Viewport{
		Scale:  k * e.smallScale,
		Origin: annotate.Pt(float64(x)+float64(e.imageAt.X)*k, float64(y)+float64(e.imageAt.Y)*k),
	}
	return dst, vp
}

// outputSize is the size Done produces.
func (e *editState) outputSize() image.Point {
	if !e.beautifyOn {
		return e.img.Rect.Size()
	}
	size, _ := beautify.Layout(e.img.Rect.Size(), e.style.Padding, e.style.Aspect)
	return size
}

// finish renders the full-size result; it reports whether that worked.
func (e *editState) finish() bool {
	e.ctrl.CommitText()
	out, err := render.Render(e.img, e.ctrl.History().Current(), render.Options{})
	if err != nil {
		slog.Error("render annotations", "err", err)
		return false
	}
	if e.beautifyOn {
		if out, err = beautify.Apply(out, e.style); err != nil {
			slog.Error("beautify", "err", err)
			return false
		}
	}
	e.result = out
	return true
}

// --- Style changes ----------------------------------------------------------

func (e *editState) setShadow(blur int) {
	if blur == 0 {
		e.style.Shadow = beautify.Shadow{}
		return
	}
	e.style.Shadow = beautify.Shadow{Blur: blur, OffsetY: blur * 3 / 8, Opacity: beautify.DefaultShadow.Opacity}
}

func (e *editState) setAngle(deg int) {
	if g, ok := e.style.Background.(beautify.Gradient); ok {
		g.AngleDeg = float64(deg)
		e.style.Background = g
	}
}

// --- Window -------------------------------------------------------------------

func (e *editState) build() {
	e.win = ui.NewWindow(ui.WindowOptions{Title: EditorTitle, Width: 1100, Height: 800, MinWidth: 800, MinHeight: 560})

	body := qt.NewQWidget2()
	bl := qt.NewQHBoxLayout(body)
	bl.SetContentsMargins(0, 0, 0, 0)
	bl.SetSpacing(0)
	bl.AddWidget2(e.buildStage(), 1)
	bl.AddWidget(e.buildInspector())

	bar := kit.NewActionBar("Cancel", "Done")
	bar.AddStatus(kit.Hint("Done", "Enter"))
	bar.AddStatus(kit.Hint("Cancel", "Esc"))
	bar.AddStatus(kit.Hint("Undo", "Ctrl", "Z"))
	e.ui.footNote = qt.NewQLabel2()
	kit.Name(e.ui.footNote.QObject, "kitHint")
	bar.AddStatus(e.ui.footNote.QWidget)
	bar.Cancel.OnClicked(func() { e.win.Close() })
	bar.Primary.OnClicked(e.done)

	root := qt.NewQVBoxLayout(e.win.QWidget)
	root.SetContentsMargins(0, 0, 0, 0)
	root.SetSpacing(0)
	root.AddWidget2(body, 1)
	root.AddWidget(bar.QWidget)

	e.win.OnClose(ui.OnKeyCapture(e.win.QWidget, e.handleKey))
	e.sync()
	e.win.Show()
	e.ui.stage.SetFocus()
}

func (e *editState) done() {
	if e.finish() {
		e.win.Close()
	}
}

// handleKey runs before focused widgets see a key. While text is being
// typed only Esc (which finishes the text) is taken.
func (e *editState) handleKey(k ui.Key) bool {
	if e.ui.text.HasFocus() {
		if k.Code == qt.Key_Escape {
			e.ui.text.Commit()
			return true
		}
		return false
	}
	switch {
	case k.IsEnter() && k.Plain():
		e.done()
		return true
	case k.Code == qt.Key_Escape && k.Plain():
		if !e.ctrl.Escape() {
			e.win.Close()
			return true
		}
		e.sync()
		return true
	case HandleKey(k, e.ctrl):
		e.sync()
		return true
	}
	return false
}

func (e *editState) buildStage() *qt.QWidget {
	stage := kit.NewStage(e.paintStage)
	stage.SetMouseTracking(true)
	stage.SetFocusPolicy(qt.ClickFocus)
	e.ui.stage = stage
	e.ui.text = NewTextInput(stage, e.ctrl, e.sync)

	l := qt.NewQVBoxLayout(stage)
	l.SetContentsMargins(0, kit.S3, 0, kit.S3)
	l.AddWidget3(e.buildToolPill().QWidget, 0, qt.AlignHCenter)
	l.AddStretch()
	e.ui.size = kit.Badge("")
	l.AddWidget3(e.ui.size.QWidget, 0, qt.AlignHCenter)

	at := func(ev *qt.QMouseEvent) annotate.Point {
		_, vp := e.layout(image.Pt(stage.Width(), stage.Height()))
		pos := ev.Position()
		return vp.ToImage(pos.X(), pos.Y())
	}
	shift := func(ev *qt.QMouseEvent) bool { return ev.Modifiers()&qt.ShiftModifier != 0 }
	pressed := false
	stage.OnMousePressEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if ev.Button() != qt.LeftButton {
			return
		}
		stage.SetFocus()
		pressed = true
		e.ctrl.Press(at(ev))
		e.sync()
	})
	stage.OnMouseMoveEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		p := at(ev)
		if pressed {
			e.ctrl.Drag(p, shift(ev))
			e.dragged()
		}
		ui.SetCursor(stage, e.cursor(p))
	})
	stage.OnMouseReleaseEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		if !pressed || ev.Button() != qt.LeftButton {
			return
		}
		pressed = false
		e.ctrl.Release(at(ev), shift(ev))
		e.sync()
	})
	stage.OnMouseDoubleClickEvent(func(_ func(*qt.QMouseEvent), ev *qt.QMouseEvent) {
		e.ctrl.DoubleClick(at(ev))
		e.sync()
	})
	return stage
}

// cursor is the pointer shape over image point p.
func (e *editState) cursor(p annotate.Point) qt.CursorShape {
	switch {
	case e.ctrl.OnShapeHandle(p):
		return qt.SizeAllCursor
	case e.ctrl.Tool() == ToolSelect && e.ctrl.ShapeAt(p):
		return qt.OpenHandCursor
	case e.ctrl.Tool() == ToolSelect:
		return qt.ArrowCursor
	case e.ctrl.Tool() == ToolText:
		return qt.IBeamCursor
	default:
		return qt.CrossCursor
	}
}

func (e *editState) buildToolPill() *kit.ToolPill {
	pill := kit.NewToolPill()
	e.ui.tools = AddToolButtons(pill, e.ctrl, e.sync)
	return pill
}

func (e *editState) paintStage(p *qt.QPainter, size image.Point) {
	e.refreshPreview()
	if e.framed == nil {
		return
	}
	dst, vp := e.layout(size)
	p.SetRenderHint(qt.QPainter__SmoothPixmapTransform)
	p.DrawImage6(ui.QRect(dst), e.framed)
	// A hairline keeps the edge visible on a background like the stage's.
	ui.StrokeRect(p, dst.Inset(-1), 1, ui.Colors().Border)
	PaintShapeSelection(p, e.ctrl, vp)
	PaintTextBox(p, e.ctrl, vp)
	e.ctrl.SetTolerance(4 / vp.Scale)
}

// --- Inspector ----------------------------------------------------------------

func (e *editState) buildInspector() *qt.QWidget {
	panel := qt.NewQWidget2()
	l := qt.NewQVBoxLayout(panel)
	l.SetContentsMargins(kit.S4, kit.S4, kit.S4, kit.S4)
	l.SetSpacing(kit.S2)

	e.ui.style = NewStylePanel(e.ctrl, e.win.QWidget, e.sync)
	l.AddWidget(e.ui.style.QWidget)

	head := qt.NewQWidget2()
	hl := qt.NewQHBoxLayout(head)
	hl.SetContentsMargins(0, kit.S4, kit.S1, 0)
	hl.AddWidget2(kit.GroupTitle("Beautify").QWidget, 1)
	e.ui.bfySwitch = kit.NewSwitch(e.beautifyOn)
	e.ui.bfySwitch.SetToolTip("Put the screenshot on a background")
	e.ui.bfySwitch.OnToggled(func(on bool) {
		e.beautifyOn = on
		e.sync()
	})
	hl.AddWidget(e.ui.bfySwitch.QWidget)
	l.AddWidget(head)
	e.ui.offNote = kit.Note("Off: Done saves the screenshot and its annotations at their own size, without a background.")
	l.AddWidget(e.ui.offNote.QWidget)
	e.ui.bfyBody = e.buildBeautifyGroup().QWidget
	l.AddWidget(e.ui.bfyBody)
	l.AddStretch()

	scroll := kit.ScrollPage(panel)
	kit.Name(scroll.QObject, "kitInspector")
	fitInspector(scroll)
	return scroll.QWidget
}

// fitInspector keeps the inspector's content at least panelWidth wide, and
// wide enough for its widest row, and widens the panel by the scrollbar
// while one shows rather than letting the scrollbar cover the content.
// The content keeps its width either way, so its height, and with it the
// scrollbar, stays put.
//
// The fit is redone whenever its inputs can change: the scrollbar's range,
// the content's layout (its minimum width), and the viewport's size, which
// changes when the stylesheet gives the scroll area its frame on polish.
// The filter sees events before their target does, which is why it watches
// the viewport's resize rather than the scroll area's polish.
func fitInspector(scroll *qt.QScrollArea) {
	bar := scroll.VerticalScrollBar()
	content := scroll.Widget()
	fit := func() {
		w := max(panelWidth, content.MinimumSizeHint().Width()) + 2*scroll.FrameWidth()
		if bar.Maximum() > 0 {
			w += bar.SizeHint().Width()
		}
		scroll.SetFixedWidth(w)
	}
	bar.OnRangeChanged(func(int, int) { fit() })

	filter := qt.NewQObject2(scroll.QObject)
	filter.OnEventFilter(func(super func(*qt.QObject, *qt.QEvent) bool, watched *qt.QObject, ev *qt.QEvent) bool {
		if t := ev.Type(); t == qt.QEvent__LayoutRequest || t == qt.QEvent__Resize {
			fit()
		}
		return super(watched, ev)
	})
	content.InstallEventFilter(filter)           // LayoutRequest
	scroll.Viewport().InstallEventFilter(filter) // Resize
	fit()
}

func (e *editState) buildBeautifyGroup() *kit.Group {
	g := kit.NewGroup()
	items := make([]kit.Swatch, len(beautify.Presets))
	for i, p := range beautify.Presets {
		items[i] = kit.Swatch{Background: backgroundCSS(p.Background), Tooltip: p.Name}
	}
	e.ui.bgSwatch = kit.NewSwatches(items, 5, false)
	e.ui.bgSwatch.OnChange(func(i int) {
		e.style.Background = beautify.Presets[i].Background
		e.sync()
	})
	custom := kit.Button("Custom colour…")
	custom.OnClicked(func() {
		start := color.NRGBA{R: 0x33, G: 0x41, B: 0x55, A: 0xff}
		if s, ok := e.style.Background.(beautify.Solid); ok {
			start = s.Color
		}
		c := qt.QColorDialog_GetColor3(ui.QColor(start), e.win.QWidget, "Background colour")
		if c.IsValid() {
			col := ui.NRGBA(c)
			col.A = 0xff // backgrounds are opaque
			e.style.Background = beautify.Solid{Color: col}
			e.sync()
		}
	})
	bg := qt.NewQWidget2()
	bgl := qt.NewQVBoxLayout(bg)
	bgl.SetContentsMargins(0, 0, 0, 0)
	bgl.SetSpacing(kit.S2)
	bgl.AddWidget(e.ui.bgSwatch.QWidget)
	bgl.AddWidget(custom.QWidget)
	g.Add(kit.Column("Background", nil, bg))

	px := func(v int) string { return fmt.Sprintf("%d px", v) }
	e.ui.angle = kit.NewSliderRow("Angle", 0, 360, 135, func(v int) string { return fmt.Sprintf("%d°", v) })
	e.ui.angle.OnChange(func(v int) { e.styleChange(func() { e.setAngle(v) }) })
	e.ui.padding = kit.NewSliderRow("Padding", 0, maxPaddingUI, e.style.Padding, px)
	e.ui.padding.OnChange(func(v int) { e.styleChange(func() { e.style.Padding = v }) })
	e.ui.radius = kit.NewSliderRow("Corners", 0, e.maxRadius, e.style.CornerRadius, px)
	e.ui.radius.OnChange(func(v int) { e.styleChange(func() { e.style.CornerRadius = v }) })
	e.ui.shadow = kit.NewSliderRow("Shadow", 0, maxShadowUI, e.style.Shadow.Blur, func(v int) string {
		if v == 0 {
			return "off"
		}
		return px(v)
	})
	e.ui.shadow.OnChange(func(v int) { e.styleChange(func() { e.setShadow(v) }) })
	for _, s := range []*kit.SliderRow{e.ui.angle, e.ui.padding, e.ui.radius, e.ui.shadow} {
		g.Add(s.QWidget)
	}

	aspects := make([]kit.Option, len(beautify.Aspects))
	for i, a := range beautify.Aspects {
		label := string(a)
		if a == beautify.AspectAuto {
			label = "Auto"
		}
		aspects[i] = kit.Option{Value: string(a), Label: label}
	}
	e.ui.aspect = kit.NewSegmented(aspects, string(e.style.Aspect))
	e.ui.aspect.Stretch()
	e.ui.aspect.OnChange(func(v string) {
		e.style.Aspect = beautify.Aspect(v)
		e.sync()
	})
	g.Add(kit.Column("Aspect ratio", nil, e.ui.aspect.QWidget))
	return g
}

// styleChange applies a slider change unless sync is moving the sliders.
func (e *editState) styleChange(apply func()) {
	if e.ui.syncing {
		return
	}
	apply()
	e.sync()
}

// backgroundCSS draws a background as a swatch stylesheet background.
func backgroundCSS(bg beautify.Background) string {
	switch bg := bg.(type) {
	case beautify.Gradient:
		return fmt.Sprintf("qlineargradient(x1:0, y1:0, x2:1, y2:1, stop:0 %s, stop:1 %s)", ui.CSS(bg.From), ui.CSS(bg.To))
	case beautify.Solid:
		return ui.CSS(bg.Color)
	default:
		return "palette(mid)"
	}
}

// sync brings every widget up to date with the controller and the style.
func (e *editState) sync() {
	u := &e.ui
	u.syncing = true
	defer func() { u.syncing = false }()

	u.tools.Sync()

	u.style.Sync()

	// Beautify.
	u.bfySwitch.SetChecked(e.beautifyOn)
	u.bfyBody.SetVisible(e.beautifyOn)
	u.offNote.SetVisible(!e.beautifyOn)
	u.bgSwatch.Select(presetIndex(e.style.Background))
	g, gradient := e.style.Background.(beautify.Gradient)
	u.angle.SetVisible(gradient)
	if gradient {
		u.angle.SetValue(int(g.AngleDeg))
	}
	u.padding.SetValue(e.style.Padding)
	u.radius.SetValue(e.style.CornerRadius)
	u.shadow.SetValue(e.style.Shadow.Blur)
	u.aspect.SetValue(string(e.style.Aspect))
	if e.beautifyOn {
		u.footNote.SetText("Done also saves the Beautify style as your default")
	} else {
		u.footNote.SetText("Beautify is off: saving the screenshot as it is")
	}
	e.dragged()
	if !u.text.Editing() && !u.stage.HasFocus() {
		u.stage.SetFocus()
	}
}

// dragged is the part of sync a drag can change: the shapes on the stage,
// the output size (when cropping) and the text box position.
func (e *editState) dragged() {
	u := &e.ui
	size := e.outputSize()
	u.size.SetText(fmt.Sprintf("%d × %d", size.X, size.Y))
	_, vp := e.layout(image.Pt(u.stage.Width(), u.stage.Height()))
	u.text.Sync(vp)
	u.stage.Update()
}

func presetIndex(bg beautify.Background) int {
	for i, p := range beautify.Presets {
		if p.Background.String() == bg.String() {
			return i
		}
	}
	return -1
}

// shapeName is a shape kind's display name.
func shapeName(s annotate.Shape) string {
	for _, info := range Tools {
		if toolKind(info.Tool) == s.Kind() {
			return info.Name
		}
	}
	return "Shape"
}
