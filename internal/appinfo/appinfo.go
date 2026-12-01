// Package appinfo holds recap-qt's identity: the application ID shared by the
// desktop file, AppStream metadata, Flatpak, the icon theme name and the
// Windows AppUserModelID, and the icon drawn in code.
package appinfo

const (
	// ID is the reverse-DNS application ID used everywhere recap-qt is
	// installed or identified.
	ID = "io.github.oppossome.recap_qt"
	// Name is the human-readable and executable name.
	Name = "recap-qt"
)
