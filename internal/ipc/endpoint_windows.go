package ipc

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/Microsoft/go-winio"
)

// pipeName is the per-user named pipe.
var pipeName = func() string {
	user := os.Getenv("USERNAME")
	user = strings.Map(func(r rune) rune {
		if r == '\\' || r == '/' {
			return '_'
		}
		return r
	}, user)
	return `\\.\pipe\recap-qt-` + user
}

// Listen claims the daemon endpoint, returning ErrAlreadyRunning if another
// daemon owns it. Named pipes vanish with their process, so there is no
// stale state to clean up.
func Listen(ctx context.Context) (net.Listener, error) {
	if conn, err := winio.DialPipeContext(ctx, pipeName()); err == nil {
		_ = conn.Close()
		return nil, ErrAlreadyRunning
	}
	// The default security descriptor only grants access to the creator
	// (plus SYSTEM and administrators).
	ln, err := winio.ListenPipe(pipeName(), &winio.PipeConfig{MessageMode: false})
	if err != nil {
		return nil, fmt.Errorf("listen on %s: %w", pipeName(), err)
	}
	return ln, nil
}

func dial(ctx context.Context) (net.Conn, error) {
	conn, err := winio.DialPipeContext(ctx, pipeName())
	if err == nil {
		return conn, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNoDaemon
	}
	return nil, fmt.Errorf("connect to daemon: %w", err)
}
