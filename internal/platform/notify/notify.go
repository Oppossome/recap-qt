// Package notify shows desktop notifications.
package notify

import "errors"

// ErrUnsupported means this platform has no notification backend yet.
var ErrUnsupported = errors.New("desktop notifications are not supported on this platform")

// Urgency of a notification.
type Urgency byte

// Urgency levels (freedesktop values).
const (
	Low      Urgency = 0
	Normal   Urgency = 1
	Critical Urgency = 2
)

// Notification is a message to show.
type Notification struct {
	Summary string
	Body    string
	Urgency Urgency
}
