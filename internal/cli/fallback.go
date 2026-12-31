package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type threadInfo struct {
	ID, Path  string
	Ephemeral bool
}
type threadResult struct {
	Thread                        threadInfo
	Model, Cwd, ApprovalsReviewer string
	ApprovalPolicy                json.RawMessage
	Sandbox                       json.RawMessage
	ReasoningEffort               string
	ServiceTier                   json.RawMessage
	ActivePermissionProfile       *struct{ ID string }
}

type fallbackReason string

const (
	stayConnected  fallbackReason = ""
	quotaExhausted fallbackReason = "Usage exhausted."
	reserveReached fallbackReason = "Fallback threshold reached."
)

type session struct {
	threshold    int
	init         []byte
	pending      map[string]string
	thread       threadInfo
	settings     threadResult
	attempted    map[string]bool
	quota        limits
	betweenTurns bool
}

func newSession(threshold int) *session {
	return &session{threshold: threshold, pending: map[string]string{}, attempted: map[string]bool{}}
}

func (c *session) recordRequest(m message, data []byte) {
	if len(m.ID) == 0 || m.Method == "" {
		return
	}
	if m.Method == "initialize" {
		c.init = data
	}
	if m.Method == "turn/start" {
		var turn struct {
			ThreadID, Model, Cwd, Effort, ApprovalsReviewer, Permissions string
			ApprovalPolicy, SandboxPolicy, ServiceTier                   json.RawMessage
		}
		if json.Unmarshal(m.Params, &turn) == nil && turn.ThreadID == c.thread.ID {
			c.betweenTurns = false
			clear(c.attempted)
			if turn.Model != "" {
				c.settings.Model = turn.Model
			}
			if turn.Cwd != "" {
				c.settings.Cwd = turn.Cwd
			}
			if turn.Effort != "" {
				c.settings.ReasoningEffort = turn.Effort
			}
			if len(turn.ServiceTier) > 0 {
				c.settings.ServiceTier = turn.ServiceTier
			}
			if turn.ApprovalsReviewer != "" {
				c.settings.ApprovalsReviewer = turn.ApprovalsReviewer
			}
			if len(turn.ApprovalPolicy) > 0 && string(turn.ApprovalPolicy) != "null" {
				c.settings.ApprovalPolicy = turn.ApprovalPolicy
			}
			if len(turn.SandboxPolicy) > 0 && string(turn.SandboxPolicy) != "null" {
				c.settings.Sandbox = turn.SandboxPolicy
			}
			if turn.Permissions != "" && (c.settings.ActivePermissionProfile == nil || turn.Permissions != c.settings.ActivePermissionProfile.ID) {
				c.settings.Sandbox = nil
			}
		}
	}
	c.pending[string(m.ID)] = m.Method
}

func (c *session) observeQuota(data json.RawMessage, full bool) {
	var update struct {
		RateLimits struct {
			LimitID            string
			Primary, Secondary *window
		}
	}
	if json.Unmarshal(data, &update) != nil {
		return
	}
	q := update.RateLimits
	if q.LimitID != "" && q.LimitID != "codex" {
		return
	}
	// Notifications can contain just one of the two quota windows.
	if full || q.Primary != nil {
		c.quota.Primary = q.Primary
	}
	if full || q.Secondary != nil {
		c.quota.Secondary = q.Secondary
	}
}

// Decide once per turn. A quota notification can arrive on either side of
// completion, and only an interrupted turn needs another turn/start.
func (c *session) observeMessage(m message) fallbackReason {
	if c.recordResponse(m) {
		return quotaExhausted
	}
	if c.betweenTurns && c.quota.atThreshold(time.Now(), c.threshold) {
		c.betweenTurns = false
		return reserveReached
	}
	return stayConnected
}

func (c *session) recordResponse(m message) bool {
	if m.Method == "" {
		id := string(m.ID)
		method := c.pending[id]
		delete(c.pending, id)
		if method == "account/rateLimits/read" {
			c.observeQuota(m.Result, true)
		}
		if method == "thread/start" || method == "thread/resume" {
			var result threadResult
			// Codex also starts ephemeral helper threads, for example to name the
			// chat. They have no history to resume, so they never become the chat.
			// A later chat, from /new or /resume, replaces the one before it: the
			// terminal shows one chat at a time, and that is the one to carry over.
			if json.Unmarshal(m.Result, &result) == nil && result.Thread.ID != "" && !result.Thread.Ephemeral {
				if c.thread.ID != result.Thread.ID {
					c.betweenTurns = false
					clear(c.attempted)
				}
				c.thread = result.Thread
				c.settings = result
			}
		}
	}
	if m.Method == "account/rateLimits/updated" {
		c.observeQuota(m.Params, false)
	}
	if m.Method == "thread/settings/updated" {
		var update struct {
			ThreadID       string
			ThreadSettings struct {
				Effort      string
				ServiceTier json.RawMessage
			}
		}
		if json.Unmarshal(m.Params, &update) == nil && update.ThreadID != "" && update.ThreadID == c.thread.ID {
			if update.ThreadSettings.Effort != "" {
				c.settings.ReasoningEffort = update.ThreadSettings.Effort
			}
			if len(update.ThreadSettings.ServiceTier) > 0 {
				c.settings.ServiceTier = update.ThreadSettings.ServiceTier
			}
		}
		return false
	}
	if m.Method != "turn/completed" {
		return false
	}
	var event struct {
		ThreadID string
		Turn     struct {
			Status string
			Error  struct{ CodexErrorInfo json.RawMessage }
		}
	}
	if json.Unmarshal(m.Params, &event) != nil || event.ThreadID == "" || event.ThreadID != c.thread.ID {
		return false
	}
	// Quota notifications can arrive just after the completed turn.
	c.betweenTurns = event.Turn.Status == "completed"
	return event.Turn.Status == "failed" && string(event.Turn.Error.CodexErrorInfo) == `"usageLimitExceeded"`
}

var rolloutName = regexp.MustCompile(`^[0-9]{4}/[0-9]{2}/[0-9]{2}/rollout-[0-9T:-]+-([0-9a-f-]{36})\.jsonl$`)

// Share just the exhausted thread. Never overwrite another profile's copy.
func (t threadInfo) link(from, to string) (func(), error) {
	from, err := filepath.EvalSymlinks(from)
	if err != nil {
		return nil, err
	}
	to, err = filepath.EvalSymlinks(to)
	if err != nil {
		return nil, err
	}
	t.Path, err = filepath.EvalSymlinks(t.Path)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(filepath.Join(from, "sessions"), t.Path)
	if err != nil {
		return nil, err
	}
	match := rolloutName.FindStringSubmatch(filepath.ToSlash(rel))
	if match == nil || match[1] != t.ID {
		return nil, errors.New("unrecognized Codex session path")
	}
	src, err := os.Lstat(t.Path)
	if err != nil || !src.Mode().IsRegular() {
		return nil, errors.New("missing session file")
	}
	dst := filepath.Join(to, "sessions", rel)
	if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(filepath.Dir(dst)); err != nil || real != filepath.Dir(dst) {
		return nil, errors.New("invalid destination path")
	}
	if err = os.Link(t.Path, dst); err != nil {
		if info, e := os.Lstat(dst); e == nil && os.SameFile(src, info) {
			return func() {}, nil
		}
		return nil, err
	}
	return func() {
		if info, e := os.Lstat(dst); e == nil && os.SameFile(src, info) {
			_ = os.Remove(dst)
		}
	}, nil
}

func packet(id string, method string, params any) []byte {
	b, _ := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	return b
}

func (c *session) resume(ctx context.Context, b *backend) (threadInfo, error) {
	if _, err := b.request(ctx, c.init); err != nil {
		return threadInfo{}, err
	}
	if err := b.send([]byte(`{"method":"initialized"}`)); err != nil {
		return threadInfo{}, err
	}
	var policy struct{ Type string }
	if json.Unmarshal(c.settings.Sandbox, &policy) != nil {
		return threadInfo{}, errors.New("unknown sandbox")
	}
	sandbox := map[string]string{"readOnly": "read-only", "workspaceWrite": "workspace-write", "dangerFullAccess": "danger-full-access"}[policy.Type]
	if sandbox == "" {
		return threadInfo{}, errors.New("unsupported sandbox")
	}
	params := map[string]any{"threadId": c.thread.ID, "cwd": c.settings.Cwd, "model": c.settings.Model, "approvalPolicy": c.settings.ApprovalPolicy, "approvalsReviewer": c.settings.ApprovalsReviewer, "sandbox": sandbox}
	if len(c.settings.ServiceTier) > 0 {
		params["serviceTier"] = c.settings.ServiceTier
	}
	if c.settings.ReasoningEffort != "" {
		params["config"] = map[string]string{"model_reasoning_effort": c.settings.ReasoningEffort}
	}
	result, err := b.request(ctx, packet("cx-resume", "thread/resume", params))
	if err != nil {
		return threadInfo{}, err
	}
	var resumed threadResult
	if json.Unmarshal(result, &resumed) != nil || resumed.Thread.ID != c.thread.ID || string(resumed.Sandbox) != string(c.settings.Sandbox) || string(resumed.ApprovalPolicy) != string(c.settings.ApprovalPolicy) || resumed.ApprovalsReviewer != c.settings.ApprovalsReviewer || resumed.Model != c.settings.Model || resumed.Cwd != c.settings.Cwd {
		return threadInfo{}, errors.New("thread or settings mismatch")
	}
	before, e1 := os.Stat(c.thread.Path)
	after, e2 := os.Stat(resumed.Thread.Path)
	if e1 != nil || e2 != nil || !os.SameFile(before, after) {
		return threadInfo{}, errors.New("resumed a different session file")
	}
	return resumed.Thread, nil
}

func (c *session) fallback(ctx context.Context, s *state, active string, running *backend, notify func([]byte) error) (*backend, string, error) {
	if len(c.init) == 0 || c.thread.ID == "" {
		return nil, "", errors.New("cannot switch before the chat has started")
	}
	if len(c.pending) > 0 {
		return nil, "", fmt.Errorf("cannot switch with %d outstanding requests", len(c.pending))
	}
	current, err := load()
	if err != nil || current.index(active) < 0 {
		return nil, "", errors.New("cannot reload profiles")
	}
	_, owner, err := current.probe(ctx, active)
	if err != nil || owner == "" {
		return nil, "", errors.New("cannot verify active account")
	}
	if running.external != nil && running.external.loginHash != loginHash(owner) {
		return nil, "", errors.New("active profile login changed")
	}
	c.attempted[strings.ToLower(owner)] = true
	var loginErr error
	for _, a := range current.Accounts {
		if a.Name == active || ctx.Err() != nil {
			continue
		}
		row, email, err := current.probe(ctx, a.Name)
		key := strings.ToLower(email)
		if err != nil || key == "" || c.attempted[key] || !s.standby(row, time.Now()) {
			continue
		}
		c.attempted[key] = true
		undo, err := c.thread.link(s.profile(running.profile), s.profile(a.Name))
		if err != nil {
			s.report(a.Name, "cannot link session file")
			continue
		}
		if err := s.shareSettings(a.Name); err != nil {
			undo()
			s.report(a.Name, fmt.Sprintf("share settings: %v", err))
			continue
		}
		if loginErr == nil {
			var switched bool
			switched, loginErr = running.switchLogin(ctx, current, row, c.thread.ID, notify)
			if switched {
				c.quota = limits{}
				return running, a.Name, nil
			}
		}
		b, err := s.startServer(ctx, a.Name)
		if err != nil {
			undo()
			continue
		}
		timeout, cancel := context.WithTimeout(ctx, 20*time.Second)
		t, err := c.resume(timeout, b)
		cancel()
		if err == nil {
			c.thread = t
			c.quota = limits{}
			return b, a.Name, nil
		}
		b.stop()
		undo()
		s.report(a.Name, fmt.Sprintf("resume failed: %v", err))
	}
	if loginErr != nil {
		return nil, "", loginErr
	}
	return nil, "", errors.New("no standby profile could resume this chat")
}

func (c *session) continuation() []byte {
	params := map[string]any{
		"threadId": c.thread.ID,
		// Reuse the interrupted turn's history without adding a user message.
		"input": []any{},
	}
	if len(c.settings.ServiceTier) > 0 {
		params["serviceTier"] = c.settings.ServiceTier
	}
	if c.settings.ReasoningEffort != "" {
		params["effort"] = c.settings.ReasoningEffort
	}
	return packet("cx-continue", "turn/start", params)
}
