package ui

// Edges selects window edges for layer-shell anchoring and margins.
type Edges struct {
	Left, Right, Top, Bottom bool
}

// AllEdges anchors a surface to the whole output.
var AllEdges = Edges{Left: true, Right: true, Top: true, Bottom: true}

// Margins are layer-shell margins in logical pixels.
type Margins struct {
	Left, Right, Top, Bottom int
}

// Keyboard selects whether a layer-shell surface receives keyboard input.
type Keyboard int

// Keyboard modes.
const (
	KeyboardNone Keyboard = iota
	KeyboardExclusive
	KeyboardOnDemand
)

// LayerOptions configures a layer-shell surface.
type LayerOptions struct {
	Namespace string
	Anchor    Edges
	Margins   Margins
	Keyboard  Keyboard
	// ExclusiveZone -1 draws over panels instead of being pushed aside.
	ExclusiveZone int
}
