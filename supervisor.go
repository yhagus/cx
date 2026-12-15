package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

func (s *state) supervise() error {
	if !s.prefs.Fallback.Enabled && !s.prefs.Warmup.Enabled {
		return s.launch(s.Selected)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var active atomic.Value
	active.Store(s.Selected)
	var args []string
	if s.prefs.Fallback.Enabled {
		dir, err := os.MkdirTemp("", "cx-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		socket := filepath.Join(dir, "rpc")
		listener, err := net.Listen("unix", socket)
		if err != nil {
			return fmt.Errorf("fallback requires a local Unix socket: %w", err)
		}
		var connected atomic.Bool
		server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/rpc" || r.Header.Get("Origin") != "" || !connected.CompareAndSwap(false, true) {
				http.Error(w, "unexpected connection", 403)
				return
			}
			defer connected.Store(false)
			up := websocket.Upgrader{}
			conn, err := up.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			if err := s.bridge(ctx, conn, &active); err != nil && ctx.Err() == nil {
				s.report(active.Load().(string), "supervisor connection ended: "+err.Error())
			}
		})}
		go server.Serve(listener)
		defer server.Close()
		args = []string{"--remote", "unix://" + socket}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if s.prefs.Warmup.Enabled {
			s.monitor(ctx, &active)
		}
	}()
	cmd := exec.Command("codex", args...)
	cmd.Env = s.environment(s.Selected)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err := cmd.Run()
	cancel()
	<-done
	return err
}

type backend struct {
	input  io.WriteCloser
	output chan []byte
	stop   context.CancelFunc
}

func (s *state) startServer(parent context.Context, name string) (*backend, error) {
	ctx, cancel := context.WithCancel(parent)
	cmd := exec.CommandContext(ctx, "codex", "app-server")
	cmd.Env = s.environment(name)
	cmd.Dir = s.project
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		cancel()
		in.Close()
		out.Close()
		return nil, err
	}
	b := &backend{in, make(chan []byte, 32), cancel}
	go func() {
		defer close(b.output)
		defer cmd.Wait()
		defer cancel()
		defer in.Close()
		scanner := bufio.NewScanner(out)
		scanner.Buffer(nil, 64<<20)
		for scanner.Scan() {
			select {
			case b.output <- []byte(scanner.Text()):
			case <-ctx.Done():
				return
			}
		}
	}()
	return b, nil
}

func (b *backend) send(data []byte) error {
	_, err := b.input.Write(append(data, '\n'))
	return err
}

type message struct {
	ID     json.RawMessage
	Method string
	Params json.RawMessage
	Result json.RawMessage
}

func (b *backend) request(ctx context.Context, data []byte) (json.RawMessage, error) {
	var req message
	if err := json.Unmarshal(data, &req); err != nil {
		return nil, err
	}
	if err := b.send(data); err != nil {
		return nil, err
	}
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case line, ok := <-b.output:
			if !ok {
				return nil, io.EOF
			}
			var msg message
			if err := json.Unmarshal(line, &msg); err != nil {
				return nil, err
			}
			if len(msg.ID) == 0 {
				continue
			}
			if msg.Method != "" || string(msg.ID) != string(req.ID) || len(msg.Result) == 0 {
				return nil, fmt.Errorf("%s rejected", req.Method)
			}
			return msg.Result, nil
		}
	}
}

type terminalConnection interface {
	SetReadLimit(int64)
	ReadMessage() (int, []byte, error)
	WriteMessage(int, []byte) error
	WriteJSON(any) error
	Close() error
}

func (s *state) bridge(parent context.Context, conn terminalConnection, active *atomic.Value) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	defer context.AfterFunc(ctx, func() { conn.Close() })()
	conn.SetReadLimit(64 << 20)
	client := make(chan []byte, 16)
	go func() {
		defer cancel()
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			select {
			case client <- data:
			case <-ctx.Done():
				return
			}
		}
	}()
	b, err := s.startServer(ctx, active.Load().(string))
	if err != nil {
		return err
	}
	defer func() { b.stop() }()
	session := newSession()
	continuing := false
	for {
		select {
		case <-ctx.Done():
			return nil
		case data := <-client:
			session.observeRequest(data)
			if err := b.send(data); err != nil {
				return err
			}
		case line, ok := <-b.output:
			if !ok {
				return io.ErrUnexpectedEOF
			}
			if continuing {
				var response message
				if json.Unmarshal(line, &response) == nil && string(response.ID) == `"cx-continue"` {
					continuing = false
					if len(response.Result) == 0 {
						if err := conn.WriteJSON(map[string]any{"method": "warning", "params": map[string]string{"message": "cx: Chat resumed, but automatic continuation failed. Send a message to continue.", "threadId": session.thread.ID}}); err != nil {
							return err
						}
					}
					continue
				}
			}
			exhausted := session.observeResponse(line)
			if err := conn.WriteMessage(websocket.TextMessage, line); err != nil {
				return err
			}
			if !exhausted {
				continue
			}
			warn := func(text string) error {
				s.report(active.Load().(string), text)
				return conn.WriteJSON(map[string]any{"method": "warning", "params": map[string]string{"message": "cx: " + text, "threadId": session.thread.ID}})
			}
			if err := warn("Usage exhausted. Checking standby profiles…"); err != nil {
				return err
			}
			next, name, err := session.fallback(ctx, s, active.Load().(string))
			if err != nil {
				if e := warn(err.Error()); e != nil {
					return e
				}
				continue
			}
			b.stop()
			b = next
			active.Store(name)
			if err := warn("Continuing this chat with " + name); err != nil {
				return err
			}
			continuing = true
			if err := b.send(session.continuation()); err != nil {
				return err
			}
		}
	}
}
