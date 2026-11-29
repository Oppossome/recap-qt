package notify

import "context"

// Send is not implemented on Windows yet; callers log instead.
func Send(context.Context, Notification) error { return ErrUnsupported }
