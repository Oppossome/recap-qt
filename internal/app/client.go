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
	resp, err := ipc.Send(ctx, ipc.Request{Command: cmd, NoSave: noSave, Backend: backend})
	switch {
	case errors.Is(err, ipc.ErrNoDaemon):
		return "", false, nil
	case err != nil:
		return "", true, fmt.Errorf("talk to goshot daemon: %w", err)
	case resp.Cancelled:
		return "", true, ErrCancelled
	case resp.Error != "":
		return "", true, fmt.Errorf("goshot daemon: %s", resp.Error)
	}
	return resp.Path, true, nil
}

// QuitDaemon asks the running daemon to exit.
func QuitDaemon(ctx context.Context) error {
	resp, err := ipc.Send(ctx, ipc.Request{Command: ipc.CmdQuit})
	switch {
	case errors.Is(err, ipc.ErrNoDaemon):
		return errors.New("goshot is not running")
	case err != nil:
		return fmt.Errorf("talk to goshot daemon: %w", err)
	case resp.Error != "":
		return fmt.Errorf("goshot daemon: %s", resp.Error)
	}
	return nil
}

// OpenSettingsViaDaemon asks a running daemon to show its settings window.
// ok is false when no daemon is running.
func OpenSettingsViaDaemon(ctx context.Context) (ok bool, err error) {
	resp, err := ipc.Send(ctx, ipc.Request{Command: ipc.CmdSettings})
	switch {
	case errors.Is(err, ipc.ErrNoDaemon):
		return false, nil
	case err != nil:
		return true, fmt.Errorf("talk to goshot daemon: %w", err)
	case resp.Error != "":
		return true, fmt.Errorf("goshot daemon: %s", resp.Error)
	}
	return true, nil
}
