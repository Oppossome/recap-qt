//go:build !windows

package ipc

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// withSocket points the endpoint at a temp path for the test.
func withSocket(t *testing.T) string {
	t.Helper()
	// Unix socket paths are length-limited; keep it short.
	dir, err := os.MkdirTemp("", "gs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	path := filepath.Join(dir, "s")
	old := socketPath
	socketPath = func() string { return path }
	t.Cleanup(func() { socketPath = old })
	return path
}

func serve(t *testing.T, h Handler) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	ln, err := Listen(ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, ln, h) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("serve: %v", err)
		}
	})
}

func TestRoundTrip(t *testing.T) {
	withSocket(t)
	serve(t, func(_ context.Context, req Request) Response {
		if req.Command == CmdCaptureArea && req.NoSave && req.Backend == "kwin" {
			return Response{Path: "/shots/x.png"}
		}
		return Response{Error: "unexpected request"}
	})
	resp, err := Send(context.Background(), Request{Command: CmdCaptureArea, NoSave: true, Backend: "kwin"})
	if err != nil || resp.Error != "" || resp.Path != "/shots/x.png" {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
}

func TestNoDaemon(t *testing.T) {
	withSocket(t)
	if _, err := Send(context.Background(), Request{Command: CmdPing}); !errors.Is(err, ErrNoDaemon) {
		t.Fatalf("err = %v, want ErrNoDaemon", err)
	}
}

func TestSecondDaemonIsRejected(t *testing.T) {
	withSocket(t)
	serve(t, func(context.Context, Request) Response { return Response{} })
	if _, err := Listen(context.Background()); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("err = %v, want ErrAlreadyRunning", err)
	}
}

func TestStaleSocketIsReplaced(t *testing.T) {
	path := withSocket(t)
	// A socket file nobody listens on, as left by a crashed daemon.
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	ln.(*net.UnixListener).SetUnlinkOnClose(false)
	_ = ln.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("setup: stale socket missing: %v", err)
	}
	serve(t, func(context.Context, Request) Response { return Response{Path: "ok"} })
	if resp, err := Send(context.Background(), Request{Command: CmdPing}); err != nil || resp.Path != "ok" {
		t.Fatalf("resp %+v err %v", resp, err)
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("socket permissions = %v, %v", info.Mode().Perm(), err)
	}
}

func TestInvalidRequestsGetErrors(t *testing.T) {
	path := withSocket(t)
	serve(t, func(context.Context, Request) Response { return Response{Path: "handled"} })
	for name, raw := range map[string]string{
		"old version":     `{"version":0,"command":"ping"}`,
		"unknown command": `{"version":1,"command":"explode"}`,
		"not json":        `hello`,
		"relative pin":    `{"version":1,"command":"pin","path":"shot.png"}`,
	} {
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = conn.Write([]byte(raw + "\n"))
		buf := make([]byte, 512)
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, _ := conn.Read(buf)
		_ = conn.Close()
		var resp Response
		if err := json.Unmarshal(buf[:n], &resp); err != nil || resp.Error == "" || resp.Path != "" {
			t.Errorf("%s: response %q should carry an error and not reach the handler", name, buf[:n])
		}
	}
}

func TestSendHonoursContext(t *testing.T) {
	withSocket(t)
	release := make(chan struct{})
	serve(t, func(ctx context.Context, _ Request) Response {
		select { // a long capture
		case <-release:
		case <-ctx.Done():
		}
		return Response{}
	})
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := Send(ctx, Request{Command: CmdCaptureArea}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want deadline exceeded", err)
	}
}
