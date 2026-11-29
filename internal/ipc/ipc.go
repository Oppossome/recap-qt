// Package ipc connects goshot commands to a running goshot daemon: one JSON
// request and one JSON response per connection, over a Unix socket (Linux)
// or a named pipe (Windows).
package ipc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// ProtocolVersion is bumped on incompatible changes; mismatched clients
// get a clear error instead of misbehaving.
const ProtocolVersion = 1

// Command is a request the daemon understands.
type Command string

// Commands.
const (
	CmdPing          Command = "ping"
	CmdCaptureArea   Command = "capture-area"
	CmdCaptureScreen Command = "capture-screen"
	CmdSettings      Command = "settings"
	CmdRecordArea    Command = "record-area"
	CmdRecordScreen  Command = "record-screen"
	CmdRecordStop    Command = "record-stop"
	CmdOCR           Command = "ocr"
	CmdPin           Command = "pin"
	CmdQuit          Command = "quit"
)

var commands = []Command{
	CmdPing, CmdCaptureArea, CmdCaptureScreen, CmdSettings, CmdQuit,
	CmdRecordArea, CmdRecordScreen, CmdRecordStop,
	CmdOCR, CmdPin,
}

// Request is sent by a client.
type Request struct {
	Version int     `json:"version"`
	Command Command `json:"command"`
	// NoSave overrides saving for captures (the --no-save flag).
	NoSave bool `json:"no_save,omitempty"`
	// Backend overrides the capture backend; empty uses the config.
	Backend string `json:"backend,omitempty"`
	// Path is the image file to pin (CmdPin).
	Path string `json:"path,omitempty"`
}

// Validate checks a decoded request.
func (r Request) Validate() error {
	if r.Version != ProtocolVersion {
		return fmt.Errorf("protocol version %d is not supported (daemon speaks %d); restart goshot", r.Version, ProtocolVersion)
	}
	if !slices.Contains(commands, r.Command) {
		return fmt.Errorf("unknown command %q", r.Command)
	}
	if r.Command == CmdPin && !filepath.IsAbs(r.Path) {
		return fmt.Errorf("pin needs an absolute image path, got %q", r.Path)
	}
	return nil
}

// Response is the daemon's reply.
type Response struct {
	Error string `json:"error,omitempty"`
	// Cancelled is set when the user cancelled the capture.
	Cancelled bool `json:"cancelled,omitempty"`
	// Path is a saved capture's file, if any.
	Path string `json:"path,omitempty"`
	// Text is the recognised text (CmdOCR).
	Text string `json:"text,omitempty"`
}

// ErrNoDaemon means no goshot daemon is listening.
var ErrNoDaemon = errors.New("goshot daemon is not running")

// ErrAlreadyRunning means another daemon already owns the endpoint.
var ErrAlreadyRunning = errors.New("goshot is already running")

// Handler serves one request. Long-running commands (captures) may block
// until finished; the client waits for the response.
type Handler func(ctx context.Context, req Request) Response

// maxMessage bounds request/response size.
const maxMessage = 64 << 10

// Serve accepts connections on ln until ctx is cancelled, handling each in
// its own goroutine. It closes ln before returning.
func Serve(ctx context.Context, ln net.Listener, h Handler) error {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("accept ipc connection: %w", err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			serveConn(ctx, conn, h)
		}()
	}
}

func serveConn(ctx context.Context, conn net.Conn, h Handler) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var req Request
	resp := Response{}
	line, err := bufio.NewReader(&limitedReader{conn, maxMessage}).ReadBytes('\n')
	switch {
	case err != nil && len(line) == 0:
		return // a liveness probe (Listen checking for a running daemon)
	case err != nil:
		resp.Error = fmt.Sprintf("read request: %v", err)
	case json.Unmarshal(line, &req) != nil:
		resp.Error = "malformed request"
	default:
		if verr := req.Validate(); verr != nil {
			resp.Error = verr.Error()
		} else {
			_ = conn.SetReadDeadline(time.Time{})
			resp = h(ctx, req)
		}
	}
	if err := writeJSON(conn, resp); err != nil {
		slog.Warn("ipc: could not send response", "err", err)
	}
}

// Send delivers req to the daemon and waits for its response. It returns
// ErrNoDaemon when no daemon is listening.
func Send(ctx context.Context, req Request) (Response, error) {
	req.Version = ProtocolVersion
	conn, err := dial(ctx)
	if err != nil {
		return Response{}, err
	}
	defer func() { _ = conn.Close() }()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()

	if err := writeJSON(conn, req); err != nil {
		return Response{}, fmt.Errorf("send request: %w", err)
	}
	line, err := bufio.NewReader(&limitedReader{conn, maxMessage}).ReadBytes('\n')
	if err != nil {
		if ctx.Err() != nil {
			return Response{}, ctx.Err() //nolint:wrapcheck // caller checks context errors
		}
		return Response{}, fmt.Errorf("read response: %w", err)
	}
	var resp Response
	if err := json.Unmarshal(line, &resp); err != nil {
		return Response{}, fmt.Errorf("malformed response: %w", err)
	}
	return resp, nil
}

func writeJSON(conn net.Conn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("encode: %w", err)
	}
	if _, err := conn.Write(append(data, '\n')); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	return nil
}

// limitedReader fails once more than n bytes have been read.
type limitedReader struct {
	r net.Conn
	n int
}

func (l *limitedReader) Read(p []byte) (int, error) {
	if l.n <= 0 {
		return 0, errors.New("message too large")
	}
	if len(p) > l.n {
		p = p[:l.n]
	}
	n, err := l.r.Read(p)
	l.n -= n
	return n, err //nolint:wrapcheck // io.Reader contract
}
