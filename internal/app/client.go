package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/Oppossome/goshot/internal/ipc"
)

// ForwardCapture asks a running daemon to perform a capture and waits for
// it. ok is false (with a nil error) when no daemon is running, so the
// caller can capture in-process instead.
func ForwardCapture(ctx context.Context, cmd ipc.Command, noSave bool, backend string) (path string, ok bool, err error) {
	resp, ok, err := callDaemon(ctx, ipc.Request{Command: cmd, NoSave: noSave, Backend: backend})
	switch {
	case !ok || err != nil:
		return "", ok, err
	case resp.Cancelled:
		return "", true, ErrCancelled
	}
	return resp.Path, true, nil
}

// QuitDaemon asks the running daemon to exit.
func QuitDaemon(ctx context.Context) error {
	_, ok, err := callDaemon(ctx, ipc.Request{Command: ipc.CmdQuit})
	if !ok {
		return errors.New("goshot is not running")
	}
	return err
}

// OpenSettingsViaDaemon asks a running daemon to show its settings window.
// ok is false when no daemon is running.
func OpenSettingsViaDaemon(ctx context.Context) (ok bool, err error) {
	_, ok, err = callDaemon(ctx, ipc.Request{Command: ipc.CmdSettings})
	return ok, err
}

// callDaemon sends req to the running daemon. ok is false (with a nil
// error) when no daemon is running; a response carrying an error is
// returned as err.
func callDaemon(ctx context.Context, req ipc.Request) (resp ipc.Response, ok bool, err error) {
	resp, err = ipc.Send(ctx, req)
	switch {
	case errors.Is(err, ipc.ErrNoDaemon):
		return ipc.Response{}, false, nil
	case err != nil:
		return ipc.Response{}, true, fmt.Errorf("talk to goshot daemon: %w", err)
	case resp.Error != "":
		return resp, true, fmt.Errorf("goshot daemon: %s", resp.Error)
	}
	return resp, true, nil
}

// ForwardOCR asks a running daemon to capture text and waits for it. ok is
// false (with a nil error) when no daemon is running.
func ForwardOCR(ctx context.Context, backend string) (text string, ok bool, err error) {
	resp, ok, err := callDaemon(ctx, ipc.Request{Command: ipc.CmdOCR, Backend: backend})
	switch {
	case !ok || err != nil:
		return "", ok, err
	case resp.Cancelled:
		return "", true, ErrCancelled
	}
	return resp.Text, true, nil
}

// ForwardPin asks a running daemon to pin the image file at path (an
// absolute path). ok is false when no daemon is running.
func ForwardPin(ctx context.Context, path string) (ok bool, err error) {
	_, ok, err = callDaemon(ctx, ipc.Request{Command: ipc.CmdPin, Path: path})
	return ok, err
}
