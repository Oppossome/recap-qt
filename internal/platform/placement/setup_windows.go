package placement

// StartPlacement is a no-op on Windows: PlacePopup positions windows
// directly.
func StartPlacement() (stop func() error, err error) {
	return func() error { return nil }, nil
}
