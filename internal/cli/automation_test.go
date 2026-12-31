package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/yhagus/cx/internal/privatefile"
)

const testThread = "01a2777e-7d55-7832-9daa-2bedd5f7297c"

func sessionPath(home string) string {
	return filepath.Join(home, "sessions", "2026", "12", "15", "rollout-2026-12-15T09-18-28-"+testThread+".jsonl")
}

func fakeServer() {
	home := os.Getenv("CODEX_HOME")
	name := filepath.Base(home)
	live := os.Getenv("CX_TEST_LIVE")
	renewed := false
	startupConfig, _ := os.ReadFile(filepath.Join(home, "config.toml"))
	path := sessionPath(home)
	var out sync.Mutex
	reply := func(format string, args ...any) {
		out.Lock()
		defer out.Unlock()
		fmt.Printf(format+"\n", args...)
	}
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var req message
		if json.Unmarshal(scanner.Bytes(), &req) != nil {
			os.Exit(2)
		}
		var result any = map[string]string{}
		switch req.Method {
		case "initialized":
			continue
		case "slow/read":
			go func(id json.RawMessage) {
				time.Sleep(300 * time.Millisecond)
				reply(`{"id":%s,"result":{}}`, id)
			}(req.ID)
			continue
		case "thread/loaded/list":
			ids := []string{testThread}
			if live == "multiple" {
				ids = append(ids, "other")
			}
			result = map[string]any{"data": ids}
		case "getAuthStatus":
			token := "private-" + name
			if renewed {
				token += "-renewed"
			}
			result = map[string]string{"authMethod": "chatgpt", "authToken": token}
		case "account/login/start":
			var login struct {
				Type string
				authTokens
			}
			if json.Unmarshal(req.Params, &login) != nil || login.Type != "chatgptAuthTokens" || login.AccountID == "" || login.AccessToken != "private-"+login.AccountID {
				os.Exit(8)
			}
			_ = os.WriteFile(filepath.Join(home, "live-"+login.AccountID), nil, 0600)
			if live == "rejected" {
				reply(`{"id":%s,"error":{"code":-1,"message":%q}}`, req.ID, login.AccessToken)
				continue
			}
			name = login.AccountID
			reply(`{"method":"account/updated","params":{"authMode":"chatgptAuthTokens"}}`)
			result = map[string]string{"type": login.Type}
		case "":
			if string(req.ID) != "42" {
				os.Exit(9)
			}
			var refreshed authTokens
			if live == "wrong-workspace" || live == "changed-login" {
				if !strings.Contains(scanner.Text(), `"error"`) || len(req.Result) != 0 {
					os.Exit(10)
				}
			} else if json.Unmarshal(req.Result, &refreshed) != nil || refreshed.AccountID != name || refreshed.AccessToken != "private-"+name+"-renewed" {
				os.Exit(11)
			}
			reply(`{"method":"turn/completed","params":{"threadId":%q,"turn":{"status":"completed"}}}`, testThread)
			continue
		case "account/read":
			if strings.Contains(string(req.Params), `"refreshToken":true`) {
				renewed = true
				if err := os.WriteFile(filepath.Join(home, "renewed"), nil, 0600); err != nil {
					os.Exit(5)
				}
			}
			email := name + "@example.org"
			if renewed && live == "changed-login" {
				email = "changed@example.org"
			}
			if name == "duplicate" {
				email = ".codex@example.org"
			}
			info := map[string]any{"account": map[string]string{"email": email, "type": "chatgpt"}}
			if live != "" {
				workspace := name
				if (live == "mismatch" || live == "unverified") && name != filepath.Base(home) {
					workspace = "unexpected"
				}
				info["workspaceRouting"] = map[string]string{"chatgptAccountId": workspace}
			}
			result = info
		case "account/rateLimits/read":
			if marker := os.Getenv("CX_TEST_QUOTA_MARKER"); marker != "" {
				if name == ".codex" {
					deadline := time.Now().Add(2 * time.Second)
					for {
						if _, err := os.Stat(marker); err == nil {
							break
						}
						if time.Now().After(deadline) {
							os.Exit(6)
						}
						time.Sleep(10 * time.Millisecond)
					}
				} else if name == "duplicate" {
					if err := os.WriteFile(marker, nil, 0600); err != nil {
						os.Exit(7)
					}
				}
			}
			var used float64
			if name == os.Getenv("CX_TEST_EMPTY") {
				used = 100
			}
			result = map[string]any{"rateLimits": map[string]any{"primary": window{Used: used, Minutes: 300, Reset: time.Now().Unix() + 600}}}
		case "thread/start", "thread/resume":
			if strings.Contains(string(req.Params), `"ephemeral":true`) {
				result = map[string]any{"thread": map[string]any{"id": "helper", "path": nil, "ephemeral": true}}
				break
			}
			if req.Method == "thread/start" {
				if os.MkdirAll(filepath.Dir(path), 0700) != nil || os.WriteFile(path, []byte("test history"), 0600) != nil {
					os.Exit(2)
				}
			} else {
				_ = os.WriteFile(filepath.Join(home, "startup.toml"), startupConfig, 0600)
				_ = os.WriteFile(filepath.Join(home, "resume.json"), req.Params, 0600)
				data, _ := os.ReadFile(path)
				if name == "broken" || live == "unverified" || string(data) != "test history" || !strings.Contains(string(req.Params), testThread) {
					reply(`{"id":%s,"error":{"code":-1}}`, req.ID)
					continue
				}
			}
			result = map[string]any{"thread": threadInfo{ID: testThread, Path: path}, "sandbox": map[string]string{"type": "readOnly"}, "model": "mock", "cwd": "/project", "approvalPolicy": "on-request", "approvalsReviewer": "user"}
		case "turn/start":
			reply(`{"id":%s,"result":{}}`, req.ID)
			if strings.Contains(string(req.Params), `"helper"`) {
				reply(`{"method":"turn/completed","params":{"threadId":"helper","turn":{"status":"completed"}}}`)
			} else if name == ".codex" && os.Getenv("CX_TEST_EARLY") != "" {
				quota := func() {
					reply(`{"method":"account/rateLimits/updated","params":{"rateLimits":{"secondary":{"usedPercent":90,"windowDurationMins":10080,"resetsAt":%d}}}}`, time.Now().Unix()+1000)
				}
				if os.Getenv("CX_TEST_EARLY") == "before" {
					quota()
				}
				reply(`{"method":"turn/completed","params":{"threadId":%q,"turn":{"status":"completed"}}}`, testThread)
				if os.Getenv("CX_TEST_EARLY") == "after" {
					quota()
				}
			} else if name == ".codex" || live == "chain" && name == "spare" {
				reply(`{"method":"thread/settings/updated","params":{"threadId":%q,"threadSettings":{"effort":"high","serviceTier":"priority"}}}`, testThread)
				reply(`{"method":"turn/completed","params":{"threadId":%q,"turn":{"status":"failed","error":{"codexErrorInfo":"usageLimitExceeded"}}}}`, testThread)
			} else if strings.Contains(string(req.Params), testThread) && strings.Contains(string(req.Params), `"input":[]`) {
				_ = os.WriteFile(filepath.Join(home, "continue.json"), req.Params, 0600)
				if live == "refresh" || live == "wrong-workspace" || live == "changed-login" {
					previous := name
					if live == "wrong-workspace" {
						previous = "other"
					}
					reply(`{"id":42,"method":"account/chatgptAuthTokens/refresh","params":{"reason":"unauthorized","previousAccountId":%q}}`, previous)
					continue
				}
				reply(`{"method":"turn/completed","params":{"threadId":%q,"turn":{"status":"completed"}}}`, testThread)
			}
			continue
		}
		data, _ := json.Marshal(map[string]any{"id": req.ID, "result": result})
		reply("%s", data)
	}
}

func fakeWarm() {
	data, _ := io.ReadAll(os.Stdin)
	cwd, _ := os.Getwd()
	if !strings.HasPrefix(filepath.Base(cwd), "cx-warm-") {
		os.Exit(3)
	}
	f, err := os.OpenFile(filepath.Join(os.Getenv("CODEX_HOME"), "requests"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		os.Exit(4)
	}
	fmt.Fprintln(f, os.Args, string(data))
	f.Close()
}

func automationHome(t *testing.T) *state {
	t.Helper()
	home := t.TempDir()
	setHome(t, home)
	stubCodex(t, home)
	t.Setenv("CX_TEST_AUTOMATION", "1")
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"duplicate", "broken", "spare"} {
		if err := edit("add", name); err != nil {
			t.Fatal(err)
		}
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFiveHourOnly(t *testing.T) {
	now := time.Now()
	full := &window{Minutes: 300, Reset: now.Unix() + 60}
	week := &window{Minutes: 10080, Reset: now.Unix() + 600}
	a := account{Checked: now.Unix(), Limits: limits{Primary: week, Secondary: full}}
	if a.warmUntil(now) != full.Reset {
		t.Fatal("missed five-hour secondary window")
	}
	full.Used = 1
	if a.warmUntil(now) != 0 {
		t.Fatal("weekly triggered warmup")
	}
	full.Used = 0
	week.Used = 100
	if a.warmUntil(now) != 0 {
		t.Fatal("exhausted account warmed")
	}
	week.Used = 0
	a.Failed = true
	if a.warmUntil(now) != 0 {
		t.Fatal("stale reading warmed")
	}
}

func TestWarmup(t *testing.T) {
	s := automationHome(t)
	if s.prefs.Warmup.Model != "gpt-6.3-astra" {
		t.Fatal("default model")
	}
	if err := os.WriteFile(filepath.Join(s.root, "config.toml"), []byte("[warmup]\nmodel='custom'\nprompt='test prompt'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { s.maintain(t.Context()) })
	}
	wg.Wait()
	for _, name := range []string{primary, "duplicate", "broken", "spare"} {
		data, err := os.ReadFile(filepath.Join(s.profile(name), "requests"))
		if name == primary || name == "duplicate" {
			if !os.IsNotExist(err) {
				t.Fatalf("warmed active login %s", name)
			}
		} else if err != nil || strings.Count(string(data), "test prompt") != 1 || !strings.Contains(string(data), "--model custom") || !strings.Contains(string(data), "--ephemeral") {
			t.Fatalf("%s: %s %v", name, data, err)
		}
	}
}

type fakeTerminal struct {
	ctx      context.Context
	requests chan []byte
	replies  chan []byte
}

func (f fakeTerminal) SetReadLimit(int64) {}
func (f fakeTerminal) Close() error       { return nil }
func (f fakeTerminal) ReadMessage() (int, []byte, error) {
	select {
	case <-f.ctx.Done():
		return 0, nil, io.EOF
	case msg := <-f.requests:
		return 1, msg, nil
	}
}
func (f fakeTerminal) WriteMessage(_ int, b []byte) error { f.replies <- b; return nil }
func (f fakeTerminal) WriteJSON(v any) error              { b, _ := json.Marshal(v); return f.WriteMessage(1, b) }

func TestContinuousFallback(t *testing.T) {
	s := automationHome(t)
	const config = "[mcp_servers.example]\ncommand = 'example'\n"
	if err := privatefile.Write(filepath.Join(s.profile(primary), "config.toml"), []byte(config)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	f := fakeTerminal{ctx, make(chan []byte, 8), make(chan []byte, 30)}
	var active atomic.Value
	active.Store(primary)
	done := make(chan error, 1)
	go func() { done <- s.bridge(ctx, f, &active) }()
	f.requests <- packet("a", "initialize", nil)
	f.requests <- []byte(`{"method":"initialized"}`)
	f.requests <- packet("b", "thread/start", nil)
	// The terminal names a new chat with an ephemeral helper thread, and polls
	// quota while the turn runs.
	f.requests <- packet("h", "thread/start", map[string]any{"ephemeral": true})
	f.requests <- packet("i", "turn/start", map[string]any{"threadId": "helper"})
	time.Sleep(100 * time.Millisecond)
	f.requests <- packet("s", "slow/read", nil)
	f.requests <- packet("c", "turn/start", map[string]any{"threadId": testThread})
	for {
		select {
		case <-ctx.Done():
			t.Fatal("fallback timed out")
		case err := <-done:
			t.Fatalf("connection closed: %v", err)
		case line := <-f.replies:
			if strings.Contains(string(line), "cx-continue") {
				t.Fatal("internal reply exposed")
			}
			if !strings.Contains(string(line), `"status":"completed"`) || !strings.Contains(string(line), testThread) {
				continue
			}
			if active.Load() != "spare" {
				t.Fatal("wrong standby")
			}
			if data, err := os.ReadFile(filepath.Join(s.profile("spare"), "startup.toml")); err != nil || string(data) != config {
				t.Error("standby started without desktop MCP settings")
			}
			for file, want := range map[string]string{"resume.json": `"config":{"model_reasoning_effort":"high"}`, "continue.json": `"effort":"high"`} {
				data, err := os.ReadFile(filepath.Join(s.profile("spare"), file))
				if err != nil || !strings.Contains(string(data), want) || !strings.Contains(string(data), `"serviceTier":"priority"`) {
					t.Errorf("%s missing high effort or priority tier: %s, %v", file, data, err)
				}
			}
			if _, err := os.Stat(sessionPath(s.profile("broken"))); !os.IsNotExist(err) {
				t.Fatal("failed resume left history behind")
			}
			cancel()
			<-done
			return
		}
	}
}

func (c *session) observeRequest(data []byte) {
	var m message
	if err := json.Unmarshal(data, &m); err != nil {
		panic(err)
	}
	c.recordRequest(m, data)
}

func (c *session) observeResponse(data []byte) fallbackReason {
	var m message
	if err := json.Unmarshal(data, &m); err != nil {
		panic(err)
	}
	return c.observeMessage(m)
}

func TestOnlyTerminalUsageTriggers(t *testing.T) {
	c := newSession(0)
	c.thread.ID = "chat"
	for _, info := range []string{"rateLimitExceeded", "serverOverloaded", "usageLimitExceeded"} {
		got := c.observeResponse([]byte(fmt.Sprintf(`{"method":"turn/completed","params":{"threadId":"chat","turn":{"status":"failed","error":{"codexErrorInfo":%q}}}}`, info)))
		if (got == quotaExhausted) != (info == "usageLimitExceeded") {
			t.Error(info)
		}
	}
}

func TestLaterChatReplacesEarlierOne(t *testing.T) {
	c := newSession(0)
	for i, id := range []string{"first", "second"} {
		req := fmt.Sprintf("s%d", i)
		c.observeRequest(packet(req, "thread/start", nil))
		c.observeResponse([]byte(fmt.Sprintf(`{"id":%q,"result":{"thread":{"id":%q}}}`, req, id)))
	}
	failed := `{"method":"turn/completed","params":{"threadId":%q,"turn":{"status":"failed","error":{"codexErrorInfo":"usageLimitExceeded"}}}}`
	if c.observeResponse([]byte(fmt.Sprintf(failed, "first"))) != stayConnected {
		t.Error("earlier chat triggered fallback")
	}
	if c.observeResponse([]byte(fmt.Sprintf(failed, "second"))) != quotaExhausted {
		t.Error("current chat did not trigger fallback")
	}
	if len(c.pending) != 0 || c.thread.ID != "second" {
		t.Fatalf("thread %q, pending %v", c.thread.ID, c.pending)
	}
}

func TestLaunchProfile(t *testing.T) {
	s := automationHome(t)
	if got := s.launchProfile(time.Now()); got != primary {
		t.Fatalf("uncached selected profile: got %s", got)
	}
	t.Setenv("CX_TEST_EMPTY", ".codex")
	s.refreshLaunchQuota(t.Context(), s.Selected)
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CX_TEST_EMPTY", "")
	if got := s.launchProfile(time.Now().Add(15 * time.Minute)); got != primary {
		t.Fatalf("stale cache: got %s", got)
	}
	got := s.launchProfile(time.Now())
	if got != "broken" {
		t.Fatalf("expected first distinct login after duplicate, got %s", got)
	}
	if err := s.saveLaunchProfile(got); err != nil {
		t.Fatal(err)
	}
	saved, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if saved.Selected != got || saved.launchProfile(time.Now().Add(15*time.Minute)) != got {
		t.Fatalf("expected %s to remain selected after cache expiry, saved %s", got, saved.Selected)
	}
}

func TestLaunchProfileChecksBothQuotaWindows(t *testing.T) {
	now := time.Unix(5000, 0)
	for _, tc := range []struct {
		name                  string
		shortReset            int64
		shortUsed, weeklyUsed float64
	}{
		{"weekly exhausted", 6000, 0, 100},
		{"weekly exhausted after five-hour reset", 4999, 0, 100},
		{"five-hour exhausted", 6000, 100, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			limited := limits{
				Primary:   &window{Minutes: 300, Reset: tc.shortReset, Used: tc.shortUsed},
				Secondary: &window{Minutes: 10080, Reset: 9000, Used: tc.weeklyUsed},
			}
			s := state{Selected: "first", Accounts: []account{
				{Name: "first", LoginHash: "a", Checked: 4900, Limits: limited},
				{Name: "second", LoginHash: "b", Checked: 4900, Limits: limited},
				{Name: "third", LoginHash: "c", Checked: 4900, Limits: limits{
					Primary:   &window{Minutes: 300, Reset: 6000, Used: 50},
					Secondary: &window{Minutes: 10080, Reset: 9000, Used: 80},
				}},
			}}
			if got := s.launchProfile(now); got != "third" {
				t.Fatalf("launched %s, want third", got)
			}
		})
	}
}

func TestExhaustionOutlivesRefreshInterval(t *testing.T) {
	now := time.Unix(10000, 0)
	a := account{Checked: 9100, Limits: limits{
		Primary:   &window{Minutes: 300, Used: 100, Reset: 10100},
		Secondary: &window{Minutes: 10080, Used: 100, Reset: 20000},
	}}
	if !a.exhausted(now) {
		t.Fatal("forgot exhaustion at cache expiry")
	}
	a.Failed = true
	if !a.exhausted(time.Unix(10100, 0)) {
		t.Fatal("failed refresh or short reset cleared weekly limit")
	}
	if a.exhausted(time.Unix(20000, 0)) {
		t.Fatal("weekly limit survived its reset")
	}
	a.Limits.Secondary.Used = 40
	if !a.exhausted(now) {
		t.Fatal("forgot short limit")
	}
	a.Limits.Primary.Used = 0
	if a.exhausted(now) || a.available(now) {
		t.Fatal("stale positive quota should be unknown")
	}
}

func TestLaunchWithExpiredWeeklyReading(t *testing.T) {
	s := automationHome(t)
	now := time.Now()
	for i := range s.Accounts {
		a := &s.Accounts[i]
		a.Checked = now.Add(-time.Hour).Unix()
		a.Limits = limits{
			Primary:   &window{Minutes: 300, Reset: now.Unix() - 1},
			Secondary: &window{Minutes: 10080, Used: 100, Reset: now.Unix() + 86400},
		}
	}
	if got, err := s.chooseLaunchProfile(t.Context()); err == nil || got != "" {
		t.Fatalf("all exhausted: got %q, %v", got, err)
	}
	s.Accounts[s.index("spare")].Limits.Secondary.Used = 30
	if got, err := s.chooseLaunchProfile(t.Context()); err != nil || got != "spare" {
		t.Fatalf("expected live check of spare, got %q, %v", got, err)
	}
}

func TestRefreshOverlapsQuotaReads(t *testing.T) {
	s := automationHome(t)
	t.Setenv("CX_TEST_QUOTA_MARKER", filepath.Join(s.root, "started"))
	if err := s.refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	current, err := load()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range current.Accounts {
		if a.Failed || a.Checked == 0 {
			t.Errorf("missing quota for %s", a.Name)
		}
	}
}

func TestFallbackEffortFollowsActiveThread(t *testing.T) {
	s := newSession(0)
	s.thread.ID = testThread
	s.observeRequest(packet("turn", "turn/start", map[string]string{"threadId": testThread, "effort": "xhigh"}))
	s.observeResponse([]byte(`{"method":"thread/settings/updated","params":{"threadId":"helper","threadSettings":{"effort":"medium"}}}`))
	if s.settings.ReasoningEffort != "xhigh" {
		t.Fatal("helper changed the active thread's effort")
	}
}

func TestThresholdLaunch(t *testing.T) {
	now := time.Now()
	row := func(name string, short, weekly float64) account {
		return account{Name: name, LoginHash: name, Checked: now.Unix(), Limits: limits{
			Primary:   &window{Used: short, Minutes: 300, Reset: now.Unix() + 600},
			Secondary: &window{Used: weekly, Minutes: 10080, Reset: now.Unix() + 3600},
		}}
	}
	s := state{Selected: "one", Accounts: []account{row("one", 20, 90), row("two", 91, 5), row("three", 89.9, 0)}}
	if got := s.launchProfile(now); got != "one" {
		t.Fatal(got)
	}
	s.prefs.Fallback.Threshold = 10
	if got := s.launchProfile(now); got != "three" {
		t.Fatal(got)
	}
	s.Accounts[0].Limits.Secondary.Reset = now.Unix()
	if got := s.launchProfile(now); got != "one" {
		t.Fatal(got)
	}
}

func TestProactiveFallback(t *testing.T) {
	for _, when := range []string{"before", "after"} {
		t.Run(when, func(t *testing.T) {
			t.Setenv("CX_TEST_EARLY", when)
			testProactiveFallback(t)
		})
	}
}

func testProactiveFallback(t *testing.T) {
	s := automationHome(t)
	s.prefs.Fallback.Threshold = 10
	for path, body := range map[string]string{
		filepath.Join(s.profile(primary), "config.toml"): "model = 'mock'\nmodel_reasoning_effort = 'medium'\n",
		filepath.Join(s.profile(primary), "hooks.json"):  "{}",
	} {
		if err := privatefile.Write(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.shareSettings("duplicate"); err != nil {
		t.Fatal(err)
	}
	hookKey := func(name string) string { return filepath.Join(s.profile(name), "hooks.json") + ":pre_tool_use:0:0" }
	saved := "model = 'mock'\nmodel_reasoning_effort = 'high'\n[hooks.state.'" + hookKey("duplicate") + "']\ntrusted_hash = 'approved'\n"
	if err := privatefile.Write(filepath.Join(s.profile("duplicate"), "config.toml"), []byte(saved)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	f := fakeTerminal{ctx, make(chan []byte, 8), make(chan []byte, 30)}
	var active atomic.Value
	active.Store(primary)
	done := make(chan error, 1)
	go func() { done <- s.bridge(ctx, f, &active) }()
	f.requests <- packet("a", "initialize", nil)
	f.requests <- []byte(`{"method":"initialized"}`)
	f.requests <- packet("b", "thread/start", nil)
	f.requests <- packet("c", "turn/start", map[string]string{"threadId": testThread})
	completed := false
	for {
		select {
		case <-ctx.Done():
			t.Fatal("threshold switch timed out")
		case err := <-done:
			t.Fatalf("connection closed: %v", err)
		case line := <-f.replies:
			if strings.Contains(string(line), `"status":"completed"`) {
				completed = true
			}
			if strings.Contains(string(line), "Continuing this chat with spare") {
				if !completed || active.Load() != "spare" {
					t.Fatal("switched before completion")
				}
				f.requests <- packet("check", "account/read", nil)
			}
			if strings.Contains(string(line), `"id":"check"`) {
				cancel()
				<-done
				if _, err := os.Stat(filepath.Join(s.profile("spare"), "continue.json")); !os.IsNotExist(err) {
					t.Fatal("replayed a successful turn")
				}
				t.Chdir(t.TempDir())
				fresh, err := load()
				if err != nil {
					t.Fatal(err)
				}
				if err := fresh.shareSettings("spare"); err != nil {
					t.Fatal(err)
				}
				for _, file := range []string{"startup.toml", "config.toml"} {
					var cfg profileSettings
					if _, err := toml.DecodeFile(filepath.Join(s.profile("spare"), file), &cfg); err != nil {
						t.Fatal(err)
					}
					if cfg.Effort != "high" {
						t.Errorf("%s lost saved effort", file)
					}
					if runtime.GOOS != "windows" && cfg.Hooks.State[hookKey("spare")]["trusted_hash"] != "approved" {
						t.Errorf("%s lost hook approval", file)
					}
				}
				return
			}
		}
	}
}

func TestThresholdQuotaUpdates(t *testing.T) {
	s := newSession(10)
	s.thread.ID = "chat"
	s.observeRequest(packet("quota", "account/rateLimits/read", nil))
	reset := time.Now().Unix() + 600
	events := []string{
		fmt.Sprintf(`{"id":"quota","result":{"rateLimits":{"primary":{"usedPercent":90,"windowDurationMins":300,"resetsAt":%d}}}}`, reset),
		fmt.Sprintf(`{"method":"account/rateLimits/updated","params":{"rateLimits":{"primary":null,"secondary":{"usedPercent":50,"windowDurationMins":10080,"resetsAt":%d}}}}`, reset),
		`{"method":"account/rateLimits/updated","params":{"rateLimits":{"limitId":"other","primary":{"usedPercent":0}}}}`,
		`{"method":"turn/completed","params":{"threadId":"helper","turn":{"status":"completed"}}}`,
	}
	for _, event := range events {
		if got := s.observeResponse([]byte(event)); got != stayConnected {
			t.Fatalf("premature fallback on %s", event)
		}
	}
	if got := s.observeResponse([]byte(`{"method":"turn/completed","params":{"threadId":"chat","turn":{"status":"completed"}}}`)); got != reserveReached {
		t.Fatal("lost quota reading after sparse update")
	}
	if got := s.observeResponse([]byte(events[1])); got != stayConnected {
		t.Fatal("repeated switch for one turn")
	}
}

func TestNoStandbyAboveThreshold(t *testing.T) {
	s := automationHome(t)
	s.prefs.Fallback.Threshold = 80
	now := time.Now()
	for i := range s.Accounts {
		a := &s.Accounts[i]
		a.Checked = now.Unix()
		a.Limits.Primary = &window{Minutes: 300, Reset: now.Unix() + 600, Used: 20}
	}
	if got, err := s.chooseLaunchProfile(t.Context()); err != nil || got != s.Selected {
		t.Fatal(got, err)
	}
}

func TestFallbackServiceTierUpdates(t *testing.T) {
	s := newSession(0)
	s.observeRequest(packet("start", "thread/start", nil))
	s.observeResponse([]byte(`{"id":"start","result":{"thread":{"id":"chat"},"serviceTier":"priority"}}`))
	check := func(want string) {
		t.Helper()
		var request struct {
			Params struct{ ServiceTier json.RawMessage }
		}
		if err := json.Unmarshal(s.continuation(), &request); err != nil {
			t.Fatal(err)
		}
		if got := string(request.Params.ServiceTier); got != want {
			t.Errorf("continuation tier = %s, want %s", got, want)
		}
	}
	check(`"priority"`)
	s.observeRequest(packet("turn", "turn/start", map[string]string{"threadId": "chat", "serviceTier": "default"}))
	s.observeResponse([]byte(`{"method":"thread/settings/updated","params":{"threadId":"helper","threadSettings":{"serviceTier":"priority"}}}`))
	s.observeResponse([]byte(`{"method":"thread/settings/updated","params":{"threadId":"chat","threadSettings":{"effort":"high"}}}`))
	check(`"default"`)
	s.observeResponse([]byte(`{"method":"thread/settings/updated","params":{"threadId":"chat","threadSettings":{"serviceTier":null}}}`))
	check("null")
}
