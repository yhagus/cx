package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

func (s *state) launchProfile(now time.Time) string {
	i := s.index(s.Selected)
	if i < 0 {
		return s.Selected
	}
	selected := s.Accounts[i]
	if !s.needsFallback(selected, now) {
		return s.Selected
	}
	for _, a := range s.Accounts {
		if a.LoginHash != "" && a.LoginHash != selected.LoginHash && s.standby(a, now) {
			return a.Name
		}
	}
	return ""
}

func (s *state) chooseLaunchProfile(ctx context.Context) (string, error) {
	now := time.Now()
	if i := s.index(s.Selected); i >= 0 && s.prefs.Fallback.Threshold > 0 && len(s.Accounts) > 1 {
		a := s.Accounts[i]
		if !a.exhausted(now) && (a.quotaExpired(now) || len(a.windows()) == 0) {
			if row, _, err := s.probe(ctx, a.Name); err == nil {
				s.Accounts[i] = row
				now = time.Now()
			}
		}
	}
	if name := s.launchProfile(now); name != "" {
		return name, nil
	}
	// Only wait for live checks when the selected profile is blocked
	// and there is no fresh alternative.
	defer spinner("Checking standby profiles")()
	selected := s.Accounts[s.index(s.Selected)]
	for _, a := range s.Accounts {
		if a.Name == selected.Name || s.needsFallback(a, now) || (a.LoginHash != "" && a.LoginHash == selected.LoginHash) {
			continue
		}
		row, _, err := s.probe(ctx, a.Name)
		if err == nil && row.LoginHash != "" && row.LoginHash != selected.LoginHash && s.standby(row, time.Now()) {
			return row.Name, nil
		}
	}
	if !selected.exhausted(now) {
		return selected.Name, nil
	}
	return "", fmt.Errorf("%s is out of quota and no other login has verified availability. Run cx quota to refresh", s.Selected)
}

func (s *state) saveLaunchProfile(name string) error {
	if name == s.Selected {
		return nil
	}
	return change(func(current *state) error {
		// Respect a concurrent cx use or a profile removed during startup.
		if current.Selected == s.Selected && current.index(name) >= 0 {
			current.Selected = name
		}
		return nil
	})
}

func (s *state) refreshLaunchQuota(ctx context.Context, launched string) {
	if running, _ := daemonRunning(s.root); running {
		return
	}
	for _, a := range s.Accounts {
		if ctx.Err() != nil {
			return
		}
		if a.Name == launched || a.quotaExpired(time.Now()) || a.LoginHash == "" {
			s.probe(ctx, a.Name)
		}
	}
}

func (s *state) supervise() error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var active atomic.Value
	finishUpdate := func() {}
	if terminal(os.Stdin) && terminal(os.Stdout) {
		finishUpdate = startupUpdate(ctx, s.root, releaseClient())
	}
	name, err := s.chooseLaunchProfile(ctx)
	if err != nil {
		return err
	}
	if len(s.Accounts) > 1 {
		go s.refreshLaunchQuota(ctx, name)
	}
	finishUpdate()
	if err := s.loadMCP(approveMCP); err != nil {
		return err
	}
	active.Store(name)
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
	s.shareSettingsOrWarn(name)
	cmd := exec.Command("codex", "--remote", "unix://"+socket)
	cmd.Env = s.environment(name)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := s.saveLaunchProfile(name); err != nil {
		fmt.Fprintf(os.Stderr, "cx: could not save selected profile %s: %v\n", name, err)
	}
	return cmd.Wait()
}

type backend struct {
	profile  string // Physical CODEX_HOME stays fixed across live login changes.
	external *liveIdentity
	input    io.WriteCloser
	output   chan []byte
	stop     context.CancelFunc
}

func (s *state) chatArgs(name string) []string {
	if name != primary {
		return s.mcp.Args
	}
	args := slices.Clone(s.mcp.Args)
	if s.desktopEffort != "" {
		args = append(args, "-c", fmt.Sprintf("model_reasoning_effort=%q", s.desktopEffort))
	}
	if s.desktopTier != "" {
		args = append(args, "-c", fmt.Sprintf("service_tier=%q", s.desktopTier))
	}
	return args
}

func (s *state) chatServer(ctx context.Context, name string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "codex", append([]string{"app-server"}, s.chatArgs(name)...)...)
	cmd.Env = append(s.environment(name), s.mcp.Env...)
	cmd.Dir = s.project
	return cmd
}

func (s *state) startServer(parent context.Context, name string) (*backend, error) {
	ctx, cancel := context.WithCancel(parent)
	cmd := s.chatServer(ctx, name)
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
	b := &backend{profile: name, input: in, output: make(chan []byte, 32), stop: cancel}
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
	return b.exchange(ctx, data, nil)
}

func (b *backend) exchange(ctx context.Context, data []byte, notify func([]byte) error) (json.RawMessage, error) {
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
				if notify != nil {
					if err := notify(line); err != nil {
						return nil, err
					}
				}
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
	session := newSession(s.prefs.Fallback.Threshold)
	continuing := false
	warn := func(text string) error {
		s.report(active.Load().(string), text)
		return conn.WriteJSON(map[string]any{"method": "warning", "params": map[string]string{"message": "cx: " + text, "threadId": session.thread.ID}})
	}
	// Set while an exhausted chat waits for outstanding requests, such as the
	// terminal's periodic quota reads, to finish before switching profiles.
	var draining <-chan time.Time
	var reason fallbackReason
	notify := func(line []byte) error { return conn.WriteMessage(websocket.TextMessage, line) }
	switchProfile := func() error {
		draining = nil
		next, name, err := session.fallback(ctx, s, active.Load().(string), b, notify)
		if err != nil {
			if errors.Is(err, errLoginUnknown) {
				_ = warn(err.Error())
				return err
			}
			return warn(err.Error())
		}
		if next != b {
			b.stop()
			b = next
		}
		active.Store(name)
		if err := warn("Continuing this chat with " + name); err != nil {
			return err
		}
		if reason != quotaExhausted {
			return nil
		}
		continuing = true
		return b.send(session.continuation())
	}
	for {
		// Hold new terminal messages until the selected login is ready.
		input := client
		if draining != nil {
			input = nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-draining:
			if err := switchProfile(); err != nil {
				return err
			}
			continue
		case data := <-input:
			var req message
			if err := json.Unmarshal(data, &req); err != nil {
				return err
			}
			if b.external != nil && changesLogin(req.Method) {
				if err := conn.WriteJSON(map[string]any{"id": req.ID, "error": map[string]any{
					"code": -32600, "message": "cx: manage sign-ins outside this chat after a live switch",
				}}); err != nil {
					return err
				}
				continue
			}
			session.recordRequest(req, data)
			if err := b.send(data); err != nil {
				return err
			}
		case line, ok := <-b.output:
			if !ok {
				return io.ErrUnexpectedEOF
			}
			var response message
			if err := json.Unmarshal(line, &response); err != nil {
				return err
			}
			if b.external != nil && response.Method == refreshMethod && len(response.ID) != 0 {
				if err := b.refreshLogin(ctx, active.Load().(string), response); err != nil {
					return err
				}
				continue
			}
			if continuing && response.Method == "" && string(response.ID) == `"cx-continue"` {
				continuing = false
				if len(response.Result) == 0 {
					if err := warn("Chat resumed, but automatic continuation failed. Send a message to continue."); err != nil {
						return err
					}
				}
				continue
			}
			trigger := session.observeMessage(response)
			if err := notify(line); err != nil {
				return err
			}
			if trigger != stayConnected && draining == nil {
				reason = trigger
				if err := warn(string(reason) + " Checking standby profiles…"); err != nil {
					return err
				}
				draining = time.After(10 * time.Second)
			}
		}
		if draining != nil && len(session.pending) == 0 {
			if err := switchProfile(); err != nil {
				return err
			}
		}
	}
}
