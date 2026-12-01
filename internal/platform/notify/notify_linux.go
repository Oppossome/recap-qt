package notify

import (
	"context"
	"fmt"

	"github.com/godbus/dbus/v5"

	"github.com/Oppossome/recap-qt/internal/appinfo"
)

// Send shows n via org.freedesktop.Notifications.
func Send(ctx context.Context, n Notification) error {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("notify: connect to session bus: %w", err)
	}
	defer func() { _ = conn.Close() }()
	hints := map[string]dbus.Variant{
		"urgency":       dbus.MakeVariant(byte(n.Urgency)),
		"desktop-entry": dbus.MakeVariant(appinfo.ID),
	}
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	var id uint32
	err = obj.CallWithContext(ctx, "org.freedesktop.Notifications.Notify", 0,
		appinfo.Name, uint32(0), "camera-photo", n.Summary, n.Body, []string{}, hints, int32(-1)).Store(&id)
	if err != nil {
		return fmt.Errorf("notify: %w", err)
	}
	return nil
}
