package annotate

import (
	"encoding/json"
	"fmt"
	"slices"
)

// State is a snapshot of an annotation document.
type State struct {
	Shapes []Shape
	// Crop limits the exported area; nil means no crop.
	Crop *Rect
}

// clone copies the slice so callers can modify it freely; shapes themselves
// are immutable values.
func (s State) clone() State {
	out := State{Shapes: slices.Clone(s.Shapes)}
	if s.Crop != nil {
		c := *s.Crop
		out.Crop = &c
	}
	return out
}

// WithShape returns a copy with shape appended.
func (s State) WithShape(shape Shape) State {
	out := s.clone()
	out.Shapes = append(out.Shapes, shape)
	return out
}

// WithReplaced returns a copy with shape i replaced.
func (s State) WithReplaced(i int, shape Shape) State {
	out := s.clone()
	out.Shapes[i] = shape
	return out
}

// WithoutShape returns a copy with shape i removed.
func (s State) WithoutShape(i int) State {
	out := s.clone()
	out.Shapes = slices.Delete(out.Shapes, i, i+1)
	return out
}

// WithCrop returns a copy with the crop set (nil clears it).
func (s State) WithCrop(r *Rect) State {
	out := s.clone()
	out.Crop = nil
	if r != nil {
		c := *r
		out.Crop = &c
	}
	return out
}

// HitTest returns the index of the topmost shape at p, or -1.
func (s State) HitTest(p Point, tol float64) int {
	for i := len(s.Shapes) - 1; i >= 0; i-- {
		if s.Shapes[i].Hit(p, tol) {
			return i
		}
	}
	return -1
}

// maxHistory bounds memory used by undo snapshots.
const maxHistory = 200

// History is an undo/redo stack of document states.
type History struct {
	cur        State
	undo, redo []State
	version    int
}

// NewHistory starts a history at an empty document.
func NewHistory() *History { return &History{} }

// Current returns the current state. Do not modify the returned slice.
func (h *History) Current() State { return h.cur }

// Version increases on every change, for render caching.
func (h *History) Version() int { return h.version }

// Apply makes s the current state as one undoable step.
func (h *History) Apply(s State) {
	h.undo = append(h.undo, h.cur)
	if len(h.undo) > maxHistory {
		h.undo = h.undo[len(h.undo)-maxHistory:]
	}
	h.redo = nil
	h.cur = s
	h.version++
}

// Undo reverts the last step; it reports whether anything changed.
func (h *History) Undo() bool {
	if len(h.undo) == 0 {
		return false
	}
	h.redo = append(h.redo, h.cur)
	h.cur = h.undo[len(h.undo)-1]
	h.undo = h.undo[:len(h.undo)-1]
	h.version++
	return true
}

// Redo re-applies the last undone step.
func (h *History) Redo() bool {
	if len(h.redo) == 0 {
		return false
	}
	h.undo = append(h.undo, h.cur)
	h.cur = h.redo[len(h.redo)-1]
	h.redo = h.redo[:len(h.redo)-1]
	h.version++
	return true
}

// CanUndo reports whether Undo would change anything.
func (h *History) CanUndo() bool { return len(h.undo) > 0 }

// CanRedo reports whether Redo would change anything.
func (h *History) CanRedo() bool { return len(h.redo) > 0 }

// envelope tags a shape with its concrete type in JSON.
type envelope struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

type stateJSON struct {
	Version int        `json:"version"`
	Shapes  []envelope `json:"shapes"`
	Crop    *Rect      `json:"crop,omitempty"`
}

const formatVersion = 1

// MarshalJSON encodes the state with type-tagged shapes.
func (s State) MarshalJSON() ([]byte, error) {
	out := stateJSON{Version: formatVersion, Crop: s.Crop, Shapes: make([]envelope, 0, len(s.Shapes))}
	for _, shape := range s.Shapes {
		data, err := json.Marshal(shape)
		if err != nil {
			return nil, fmt.Errorf("encode %s shape: %w", shape.Kind(), err)
		}
		out.Shapes = append(out.Shapes, envelope{Type: typeName(shape), Data: data})
	}
	return json.Marshal(out) //nolint:wrapcheck // plain encoding of known types
}

// UnmarshalJSON decodes and validates a state written by MarshalJSON.
func (s *State) UnmarshalJSON(b []byte) error {
	var in stateJSON
	if err := json.Unmarshal(b, &in); err != nil {
		return fmt.Errorf("decode annotations: %w", err)
	}
	if in.Version != formatVersion {
		return fmt.Errorf("unsupported annotation format version %d", in.Version)
	}
	shapes := make([]Shape, 0, len(in.Shapes))
	for i, env := range in.Shapes {
		shape, err := decodeShape(env)
		if err != nil {
			return fmt.Errorf("shape %d: %w", i, err)
		}
		shapes = append(shapes, shape)
	}
	*s = State{Shapes: shapes, Crop: in.Crop}
	return nil
}

func typeName(s Shape) string {
	switch s.(type) {
	case Box:
		return "box"
	case Segment:
		return "segment"
	case Stroke:
		return "stroke"
	case Text:
		return "text"
	case Counter:
		return "counter"
	default:
		return fmt.Sprintf("unknown(%T)", s)
	}
}

func decodeShape(env envelope) (Shape, error) {
	var (
		shape Shape
		err   error
	)
	switch env.Type {
	case "box":
		var v Box
		err = json.Unmarshal(env.Data, &v)
		shape = v
		if err == nil && !slices.Contains([]Kind{KindRect, KindEllipse, KindBlur, KindPixelate}, v.K) {
			return nil, fmt.Errorf("invalid box kind %q", v.K)
		}
	case "segment":
		var v Segment
		err = json.Unmarshal(env.Data, &v)
		shape = v
		if err == nil && v.K != KindLine && v.K != KindArrow {
			return nil, fmt.Errorf("invalid segment kind %q", v.K)
		}
	case "stroke":
		var v Stroke
		err = json.Unmarshal(env.Data, &v)
		shape = v
		if err == nil && v.K != KindPen && v.K != KindHighlighter {
			return nil, fmt.Errorf("invalid stroke kind %q", v.K)
		}
	case "text":
		var v Text
		err = json.Unmarshal(env.Data, &v)
		shape = v
	case "counter":
		var v Counter
		err = json.Unmarshal(env.Data, &v)
		shape = v
	default:
		return nil, fmt.Errorf("unknown shape type %q", env.Type)
	}
	if err != nil {
		return nil, fmt.Errorf("decode %s: %w", env.Type, err)
	}
	if w := shape.Style().Width; w <= 0 || w > 1000 {
		return nil, fmt.Errorf("invalid %s width %v", env.Type, w)
	}
	return shape, nil
}

// Amend replaces the current state without adding an undo step, merging the
// change into the last one (e.g. dragging through a colour picker).
func (h *History) Amend(s State) {
	h.redo = nil
	h.cur = s
	h.version++
}
