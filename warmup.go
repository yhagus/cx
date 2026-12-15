package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

func (a account) warmUntil(now time.Time) int64 {
	if a.available(now) {
		for _, w := range a.windows() {
			if w.Minutes == 300 && w.Used == 0 {
				return w.Reset
			}
		}
	}
	return 0
}

func claimWarmup(name, email string, until int64) (bool, error) {
	claimed := false
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(email)))))
	err := change(func(s *state) error {
		now := time.Now().Unix()
		if s.index(name) < 0 || until <= now || s.Warmed[key] > now {
			return nil
		}
		if s.Warmed == nil {
			s.Warmed = make(map[string]int64)
		}
		for k, v := range s.Warmed {
			if v <= now {
				delete(s.Warmed, k)
			}
		}
		s.Warmed[key] = until
		claimed = true
		return nil
	})
	return claimed, err
}

func (s *state) warm(ctx context.Context, name string) error {
	dir, err := os.MkdirTemp("", "cx-warm-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	w := s.prefs.Warmup
	cmd := exec.CommandContext(ctx, "codex", "exec", "--ephemeral", "--skip-git-repo-check", "--ignore-user-config", "--ignore-rules", "--sandbox", "read-only", "--disable", "shell_tool", "-c", "web_search=\"disabled\"", "-c", "project_doc_max_bytes=0", "-c", "model_reasoning_effort="+w.Effort, "--model", w.Model, "-")
	cmd.Dir = dir
	cmd.Env = s.environment(name)
	cmd.Stdin = strings.NewReader(w.Prompt)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	err = cmd.Run()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	detail := strings.ToLower(stderr.String())
	if strings.Contains(detail, "model") && (strings.Contains(detail, "not supported") || strings.Contains(detail, "does not exist") || strings.Contains(detail, "not available") || strings.Contains(detail, "model_not_found")) {
		return errors.New("model unavailable")
	}
	return err
}

func (s *state) report(name, msg string) {
	path := filepath.Join(s.root, "automation.log")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintln(f, time.Now().Format(time.RFC3339), name, msg)
}

func (s *state) monitor(ctx context.Context, active *atomic.Value) {
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		if current, err := load(); err == nil {
			current.prefs = s.prefs
			current.checkStandby(ctx, active)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *state) checkStandby(ctx context.Context, active *atomic.Value) {
	current := active.Load().(string)
	_, owner, err := s.probe(ctx, current)
	if err != nil || owner == "" {
		return
	}
	for _, a := range s.Accounts {
		if ctx.Err() != nil || current != active.Load() {
			return
		}
		if a.Name == current {
			continue
		}
		row, email, err := s.probe(ctx, a.Name)
		if err != nil || email == "" || strings.EqualFold(email, owner) {
			continue
		}
		if current == active.Load() {
			s.warmStandby(ctx, row, email)
		}
	}
}

func (s *state) warmStandby(ctx context.Context, row account, email string) {
	until := row.warmUntil(time.Now())
	if until == 0 || ctx.Err() != nil {
		return
	}
	claimed, err := claimWarmup(row.Name, email, until)
	if err != nil || !claimed {
		return
	}
	if err = s.warm(ctx, row.Name); err != nil {
		s.report(row.Name, fmt.Sprintf("warm-up failed for model %q (%v), skipped until reset", s.prefs.Warmup.Model, err))
	} else {
		s.report(row.Name, "warm-up completed")
	}
}
