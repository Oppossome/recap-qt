package tray

import "runtime"

// platformIcon returns the icon in the format the platform tray expects.
func platformIcon() ([]byte, error) {
	if runtime.GOOS == "windows" {
		return iconICO(16, 32, 48)
	}
	return iconPNG(64)
}
