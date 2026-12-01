//go:build linux

// Package portal implements the request/response pattern used by
// xdg-desktop-portal D-Bus interfaces.
package portal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"

	"github.com/godbus/dbus/v5"
)

const (
	busName       = "org.freedesktop.portal.Desktop"
	objectPath    = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	requestIface  = "org.freedesktop.portal.Request"
	requestPrefix = "/org/freedesktop/portal/desktop/request/"
)

// ErrCancelled is returned when the user dismissed a portal dialog.
var ErrCancelled = errors.New("portal request cancelled by user")

// Response codes defined by org.freedesktop.portal.Request.Response.
const (
	responseSuccess   uint32 = 0
	responseCancelled uint32 = 1
)

// Object returns the portal desktop object on conn.
func Object(conn *dbus.Conn) dbus.BusObject {
	return conn.Object(busName, objectPath)
}

// NewToken returns a random token suitable for handle_token/session_handle_token.
func NewToken() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("generate portal token: %w", err)
	}
	return "recapqt_" + hex.EncodeToString(b[:]), nil
}

// Call invokes a portal method that returns a Request handle and waits for
// its Response signal. options must not contain handle_token; one is added.
// args are passed before the options dictionary, which is always last.
func Call(ctx context.Context, conn *dbus.Conn, method string, options map[string]dbus.Variant, args ...any) (map[string]dbus.Variant, error) {
	token, err := NewToken()
	if err != nil {
		return nil, err
	}
	expected, err := requestPath(conn, token)
	if err != nil {
		return nil, err
	}

	// Subscribe before calling so the response cannot be missed.
	match := []dbus.MatchOption{
		dbus.WithMatchObjectPath(expected),
		dbus.WithMatchInterface(requestIface),
		dbus.WithMatchMember("Response"),
	}
	if err := conn.AddMatchSignal(match...); err != nil {
		return nil, fmt.Errorf("subscribe to portal response: %w", err)
	}
	defer func() { _ = conn.RemoveMatchSignal(match...) }()
	signals := make(chan *dbus.Signal, 4)
	conn.Signal(signals)
	defer conn.RemoveSignal(signals)

	opts := make(map[string]dbus.Variant, len(options)+1)
	for k, v := range options {
		opts[k] = v
	}
	opts["handle_token"] = dbus.MakeVariant(token)

	var handle dbus.ObjectPath
	callArgs := append(append([]any{}, args...), opts)
	if err := Object(conn).CallWithContext(ctx, method, 0, callArgs...).Store(&handle); err != nil {
		return nil, fmt.Errorf("call %s: %w", method, err)
	}

	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("wait for %s response: %w", method, ctx.Err())
		case sig := <-signals:
			if sig.Path != handle || sig.Name != requestIface+".Response" {
				continue
			}
			return parseResponse(method, sig.Body)
		}
	}
}

func parseResponse(method string, body []any) (map[string]dbus.Variant, error) {
	if len(body) != 2 {
		return nil, fmt.Errorf("%s response: unexpected body length %d", method, len(body))
	}
	code, ok := body[0].(uint32)
	if !ok {
		return nil, fmt.Errorf("%s response: code has type %T", method, body[0])
	}
	results, ok := body[1].(map[string]dbus.Variant)
	if !ok {
		return nil, fmt.Errorf("%s response: results have type %T", method, body[1])
	}
	switch code {
	case responseSuccess:
		return results, nil
	case responseCancelled:
		return nil, fmt.Errorf("%s: %w", method, ErrCancelled)
	default:
		return nil, fmt.Errorf("%s failed with response code %d", method, code)
	}
}

func requestPath(conn *dbus.Conn, token string) (dbus.ObjectPath, error) {
	names := conn.Names()
	if len(names) == 0 {
		return "", errors.New("dbus connection has no unique name")
	}
	sender := strings.ReplaceAll(strings.TrimPrefix(names[0], ":"), ".", "_")
	return dbus.ObjectPath(requestPrefix + sender + "/" + token), nil
}
