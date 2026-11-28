package annotate

import (
	"image/color"
	"math"
	"strings"
)

// Kind identifies a shape type. It is also the JSON type tag.
type Kind string

// Shape kinds.
const (
	KindRect        Kind = "rect"
	KindEllipse     Kind = "ellipse"
	KindLine        Kind = "line"
	KindArrow       Kind = "arrow"
	KindPen         Kind = "pen"
	KindHighlighter Kind = "highlighter"
	KindText        Kind = "text"
	KindCounter     Kind = "counter"
	KindBlur        Kind = "blur"
	KindPixelate    Kind = "pixelate"
)

// Style is the colours and size of a shape. Color is the foreground: the
// outline, line, text or badge colour. Fill is the background: the inside of
// rectangles and ellipses, the box behind text and the badge of a numbered
// step; a zero alpha means no fill. Width is the stroke width for
// outlines and lines, the font size for text and the radius for counters.
type Style struct {
	Color color.NRGBA `json:"color"`
	Fill  color.NRGBA `json:"fill,omitzero"`
	Width float64     `json:"width"`
}

// HasFill reports whether the style has a visible background fill.
func (s Style) HasFill() bool { return s.Fill.A > 0 }

// SupportsFill reports whether shapes of kind k use Style.Fill.
func SupportsFill(k Kind) bool {
	switch k {
	case KindRect, KindEllipse, KindText, KindCounter:
		return true
	default:
		return false
	}
}

// Shape is an annotation. Shapes are immutable values: every modifying
// method returns a new shape, which keeps undo history snapshots safe.
type Shape interface {
	Kind() Kind
	// Bounds covers everything the shape draws.
	Bounds() Rect
	// Hit reports whether p (with tolerance tol) touches the shape.
	Hit(p Point, tol float64) bool
	Translate(d Point) Shape
	// Handles are draggable control points; nil when not resizable.
	Handles() []Point
	// WithHandle moves handle i to p.
	WithHandle(i int, p Point) Shape
	Style() Style
	WithStyle(s Style) Shape
}

// Box is a shape defined by a rectangle: rectangles, ellipses and the
// blur/pixelate redaction regions.
type Box struct {
	K Kind  `json:"kind"`
	R Rect  `json:"rect"`
	S Style `json:"style"`
}

func (b Box) Kind() Kind { return b.K }

func (b Box) Style() Style { return b.S }

func (b Box) WithStyle(s Style) Shape { b.S = s; return b }

// strokes reports whether the box draws an outline of width S.Width.
// Redaction boxes have no outline.
func (b Box) strokes() bool {
	return (b.K == KindRect || b.K == KindEllipse) && b.S.Width > 0
}

func (b Box) Bounds() Rect {
	if b.strokes() {
		return b.R.Inset(-b.S.Width / 2)
	}
	return b.R
}

func (b Box) Hit(p Point, tol float64) bool {
	if b.K != KindEllipse {
		return b.Bounds().Inset(-tol).Contains(p)
	}
	r := b.Bounds().Inset(-tol)
	c := r.Center()
	rx, ry := r.Dx()/2, r.Dy()/2
	if rx <= 0 || ry <= 0 {
		return false
	}
	dx, dy := (p.X-c.X)/rx, (p.Y-c.Y)/ry
	return dx*dx+dy*dy <= 1
}

func (b Box) Translate(d Point) Shape { b.R = b.R.Translate(d); return b }

// Handles are the four corners: top-left, top-right, bottom-right,
// bottom-left.
func (b Box) Handles() []Point {
	return []Point{b.R.Min, {b.R.Max.X, b.R.Min.Y}, b.R.Max, {b.R.Min.X, b.R.Max.Y}}
}

func (b Box) WithHandle(i int, p Point) Shape {
	// The opposite corner stays fixed.
	h := b.Handles()
	if i < 0 || i >= len(h) {
		return b
	}
	b.R = RectFromPoints(h[(i+2)%4], p)
	return b
}

// Segment is a straight line or arrow from A to B.
type Segment struct {
	K Kind  `json:"kind"`
	A Point `json:"a"`
	B Point `json:"b"`
	S Style `json:"style"`
}

func (s Segment) Kind() Kind { return s.K }

func (s Segment) Style() Style { return s.S }

func (s Segment) WithStyle(st Style) Shape { s.S = st; return s }

// ArrowHead returns the head length and half-width for an arrow of style s.
func ArrowHead(s Style) (length, halfWidth float64) {
	return math.Max(s.Width*5, 16), math.Max(s.Width*3, 9)
}

func (s Segment) Bounds() Rect {
	pad := s.S.Width / 2
	if s.K == KindArrow {
		_, hw := ArrowHead(s.S)
		pad = math.Max(pad, hw)
	}
	return RectFromPoints(s.A, s.B).Inset(-pad)
}

func (s Segment) Hit(p Point, tol float64) bool {
	return distToSegment(p, s.A, s.B) <= s.S.Width/2+tol
}

func (s Segment) Translate(d Point) Shape { s.A, s.B = s.A.Add(d), s.B.Add(d); return s }

func (s Segment) Handles() []Point { return []Point{s.A, s.B} }

func (s Segment) WithHandle(i int, p Point) Shape {
	switch i {
	case 0:
		s.A = p
	case 1:
		s.B = p
	}
	return s
}

// Stroke is a freehand pen or highlighter path.
type Stroke struct {
	K      Kind    `json:"kind"`
	Points []Point `json:"points"`
	S      Style   `json:"style"`
}

func (s Stroke) Kind() Kind { return s.K }

func (s Stroke) Style() Style { return s.S }

func (s Stroke) WithStyle(st Style) Shape { s.S = st; return s }

// HighlighterWidthScale makes highlighters much thicker than pens of the
// same width setting.
const HighlighterWidthScale = 3

// EffectiveWidth is the drawn line width.
func (s Stroke) EffectiveWidth() float64 {
	if s.K == KindHighlighter {
		return s.S.Width * HighlighterWidthScale
	}
	return s.S.Width
}

func (s Stroke) Bounds() Rect { return boundsOf(s.Points).Inset(-s.EffectiveWidth() / 2) }

func (s Stroke) Hit(p Point, tol float64) bool {
	limit := s.EffectiveWidth()/2 + tol
	if len(s.Points) == 1 {
		return p.Sub(s.Points[0]).Len() <= limit
	}
	for i := 1; i < len(s.Points); i++ {
		if distToSegment(p, s.Points[i-1], s.Points[i]) <= limit {
			return true
		}
	}
	return false
}

func (s Stroke) Translate(d Point) Shape {
	pts := make([]Point, len(s.Points))
	for i, p := range s.Points {
		pts[i] = p.Add(d)
	}
	s.Points = pts
	return s
}

func (s Stroke) Handles() []Point { return nil }

func (s Stroke) WithHandle(int, Point) Shape { return s }

// Text is a text label. Pos is the top-left corner of its box.
type Text struct {
	Pos  Point  `json:"pos"`
	Text string `json:"text"`
	S    Style  `json:"style"`
}

func (t Text) Kind() Kind { return KindText }

func (t Text) Style() Style { return t.S }

func (t Text) WithStyle(s Style) Shape { t.S = s; return t }

// Layout measures the text. If the font cannot be loaded it returns an
// approximate layout so hit testing keeps working; the renderer reports the
// font error when drawing.
func (t Text) Layout() TextLayout {
	l, err := LayoutText(t.Text, t.S.Width)
	if err == nil {
		return l
	}
	lines := strings.Split(t.Text, "\n")
	longest := 0
	for _, line := range lines {
		longest = max(longest, len(line))
	}
	size := t.S.Width
	return TextLayout{Lines: lines, Width: float64(longest) * size * 0.6, LineHeight: size * 1.2, Ascent: size, Padding: size * 0.3}
}

func (t Text) Bounds() Rect {
	l := t.Layout()
	return Rect{Min: t.Pos, Max: t.Pos.Add(Point{l.Width + 2*l.Padding, l.Height() + 2*l.Padding})}
}

func (t Text) Hit(p Point, tol float64) bool { return t.Bounds().Inset(-tol).Contains(p) }

func (t Text) Translate(d Point) Shape { t.Pos = t.Pos.Add(d); return t }

func (t Text) Handles() []Point { return nil }

func (t Text) WithHandle(int, Point) Shape { return t }

// Counter is a numbered step badge.
type Counter struct {
	Center Point `json:"center"`
	N      int   `json:"n"`
	S      Style `json:"style"`
}

// CounterRadius converts a style width to the badge radius.
func CounterRadius(s Style) float64 { return math.Max(12, s.Width*3+6) }

func (c Counter) Kind() Kind { return KindCounter }

func (c Counter) Style() Style { return c.S }

func (c Counter) WithStyle(s Style) Shape { c.S = s; return c }

func (c Counter) Bounds() Rect {
	r := CounterRadius(c.S)
	return Rect{Min: c.Center.Sub(Point{r, r}), Max: c.Center.Add(Point{r, r})}
}

func (c Counter) Hit(p Point, tol float64) bool {
	return p.Sub(c.Center).Len() <= CounterRadius(c.S)+tol
}

func (c Counter) Translate(d Point) Shape { c.Center = c.Center.Add(d); return c }

func (c Counter) Handles() []Point { return nil }

func (c Counter) WithHandle(int, Point) Shape { return c }

// NextCounter returns the number for a new counter badge.
func NextCounter(shapes []Shape) int {
	n := 0
	for _, s := range shapes {
		if c, ok := s.(Counter); ok {
			n = max(n, c.N)
		}
	}
	return n + 1
}
