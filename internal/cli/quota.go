package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"
	"unicode"
)

type window struct {
	Used    float64 `json:"usedPercent"`
	Minutes int64   `json:"windowDurationMins"`
	Reset   int64   `json:"resetsAt"`
}

type limits struct {
	Primary, Secondary *window
	Plan               string `json:"planType"`
	Reached            string `json:"rateLimitReachedType"`
}

type account struct {
	Name      string
	Desktop   bool   `json:",omitempty"`
	Stale     bool   `json:",omitempty"`
	LoginHash string `json:",omitempty"`
	Checked   int64
	Failed    bool
	Limits    limits
}

func (a account) windows() []window {
	var out []window
	for _, w := range []*window{a.Limits.Primary, a.Limits.Secondary} {
		if w != nil {
			out = append(out, *w)
		}
	}
	return out
}

func (a account) recent(t time.Time) bool {
	age := t.Unix() - a.Checked
	return !a.Failed && age >= 0 && age < 900
}

func (a account) quotaExpired(t time.Time) bool {
	if !a.recent(t) {
		return true
	}
	for _, w := range a.windows() {
		if w.Reset <= t.Unix() || w.Minutes <= 0 || w.Used < 0 || w.Used > 100 {
			return true
		}
	}
	return false
}

func (a account) exhausted(t time.Time) bool {
	// A failed or overdue refresh cannot clear a known limit before its reset.
	for _, w := range a.windows() {
		if w.Used == 100 && w.Minutes > 0 && w.Reset > t.Unix() {
			return true
		}
	}
	return a.Limits.Reached != "" && !a.quotaExpired(t)
}

func (a account) available(t time.Time) bool {
	return !a.exhausted(t) && len(a.windows()) > 0 && !a.quotaExpired(t)
}

// A reserve is a preference. Only actual exhaustion blocks a launch
// when there is no suitable standby.
func (l limits) atThreshold(now time.Time, threshold int) bool {
	if threshold == 0 {
		return false
	}
	for _, w := range []*window{l.Primary, l.Secondary} {
		if w != nil && w.Minutes > 0 && w.Reset > now.Unix() && w.Used >= float64(100-threshold) && w.Used <= 100 {
			return true
		}
	}
	return false
}

func (s *state) needsFallback(a account, now time.Time) bool {
	return a.exhausted(now) || a.recent(now) && a.Limits.atThreshold(now, s.prefs.Fallback.Threshold)
}

func (s *state) standby(a account, now time.Time) bool {
	return a.available(now) && !a.Limits.atThreshold(now, s.prefs.Fallback.Threshold)
}

type rpc struct {
	in  io.Writer
	out *bufio.Scanner
}

func (r rpc) call(id int, method string, params any, result any) error {
	if err := json.NewEncoder(r.in).Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return err
	}
	for r.out.Scan() {
		var msg struct {
			ID     int
			Result json.RawMessage
			Error  json.RawMessage
		}
		if err := json.Unmarshal(r.out.Bytes(), &msg); err != nil {
			return err
		}
		if msg.ID != id {
			continue
		}
		if len(msg.Error) > 0 || len(msg.Result) == 0 || string(msg.Result) == "null" {
			if method == "account/read" || method == "account/rateLimits/read" {
				var failure struct{ Message string }
				if json.Unmarshal(msg.Error, &failure) == nil && permanentFailure(failure.Message) {
					return errStale
				}
			}
			return fmt.Errorf("%s unavailable", method)
		}
		return json.Unmarshal(msg.Result, result)
	}
	if err := r.out.Err(); err != nil {
		return err
	}
	return io.ErrUnexpectedEOF
}

type accountDetails struct {
	Account          *struct{ Email, PlanType, Type string }
	WorkspaceRouting struct{ ChatGPTAccountID string }
}

// Use a short-lived managed server for the profile. Codex owns credential
// storage and renewal, including when credentials are in the OS keychain.
func (s *state) withAccount(ctx context.Context, name string, renew bool, use func(rpc, accountDetails) error) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "codex", "app-server")
	cmd.Env = s.environment(name)
	cmd.Dir = s.profile(name)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { in.Close(); cancel(); _ = cmd.Wait() }()
	r := rpc{in, bufio.NewScanner(out)}
	r.out.Buffer(nil, 2<<20)
	var init json.RawMessage
	if err = r.call(1, "initialize", map[string]any{"clientInfo": map[string]string{"name": "cx", "version": version}}, &init); err != nil {
		return err
	}
	if _, err = fmt.Fprintln(in, `{"method":"initialized"}`); err != nil {
		return err
	}
	var user accountDetails
	if err = r.call(2, "account/read", map[string]bool{"refreshToken": renew}, &user); err != nil {
		return err
	}
	if user.Account == nil || user.Account.Type != "chatgpt" {
		return errors.New("ChatGPT sign-in required")
	}
	return use(r, user)
}

func (s *state) readQuota(ctx context.Context, name string, renew bool) (limits, string, error) {
	var email string
	var q struct{ RateLimits limits }
	err := s.withAccount(ctx, name, renew, func(r rpc, user accountDetails) error {
		email = user.Account.Email
		if err := r.call(3, "account/rateLimits/read", nil, &q); err != nil {
			return err
		}
		if q.RateLimits.Primary == nil && q.RateLimits.Secondary == nil {
			return errors.New("no quota windows reported")
		}
		q.RateLimits.Plan = user.Account.PlanType
		return nil
	})
	return q.RateLimits, email, err
}

func (s *state) probe(ctx context.Context, name string) (account, string, error) {
	return s.checkQuota(ctx, name, false)
}

func (s *state) checkQuota(ctx context.Context, name string, renew bool) (account, string, error) {
	l, email, err := s.readQuota(ctx, name, renew)
	if ctx.Err() != nil {
		return account{}, "", ctx.Err()
	}
	var row account
	e := change(func(current *state) error {
		i := current.index(name)
		if i < 0 {
			return errors.New("profile removed")
		}
		row = current.Accounts[i]
		row.Failed = err != nil
		row.Stale = errors.Is(err, errStale)
		if err == nil {
			row.Checked = time.Now().Unix()
			row.LoginHash = loginHash(email)
			row.Limits = l
		}
		current.Accounts[i] = row
		return nil
	})
	if e != nil {
		return account{}, "", fmt.Errorf("saving quota: %w", e)
	}
	return row, email, err
}

type quotaResult struct {
	row   account
	email string
	err   error
}

func (s *state) checkQuotas(ctx context.Context, renew bool) []quotaResult {
	results := make([]quotaResult, len(s.Accounts))
	// Each check starts a Codex app-server. Limit concurrent processes.
	slots := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i, a := range s.Accounts {
		if ctx.Err() != nil {
			break
		}
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			if ctx.Err() != nil {
				return
			}
			r := &results[i]
			r.row, r.email, r.err = s.checkQuota(ctx, a.Name, renew)
		})
	}
	wg.Wait()
	return results
}

func (s *state) refresh(ctx context.Context) error {
	stop := spinner("Refreshing quota")
	results := s.checkQuotas(ctx, false)
	stop()
	for i, result := range results {
		a := s.Accounts[i]
		row, email, err := result.row, result.email, result.err
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil && row.Name == "" {
			return err
		}
		if err != nil {
			fmt.Printf("%s · %v\n", a.Name, err)
		} else if s.prefs.Dashboard.ShowEmail {
			fmt.Println(a.Name, clean(email))
		}
	}
	return nil
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
}
