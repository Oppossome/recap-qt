//go:build !windows

package console

// AttachParent is a no-op outside Windows: processes inherit the terminal's
// standard streams.
func AttachParent() error { return nil }
