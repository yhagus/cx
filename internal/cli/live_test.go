package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestLiveFallback(t *testing.T) {
	for _, mode := range []string{"refresh", "wrong-workspace", "changed-login", "threshold", "chain", "multiple", "rejected", "mismatch", "unverified"} {
		t.Run(mode, func(t *testing.T) {
			s := automationHome(t)
			t.Setenv("CX_TEST_LIVE", mode)
			if err := edit("remove", "broken"); err != nil {
				t.Fatal(err)
			}
			want := "spare"
			if mode == "chain" {
				want = "backup"
				if err := edit("add", want); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "threshold" {
				s.prefs.Fallback.Threshold = 10
				t.Setenv("CX_TEST_EARLY", "after")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			f := fakeTerminal{ctx, make(chan []byte, 8), make(chan []byte, 64)}
			var active atomic.Value
			active.Store(primary)
			done := make(chan error, 1)
			go func() { done <- s.bridge(ctx, f, &active) }()
			f.requests <- packet("a", "initialize", nil)
			f.requests <- []byte(`{"method":"initialized"}`)
			f.requests <- packet("b", "thread/start", nil)
			f.requests <- packet("c", "turn/start", map[string]string{"threadId": testThread})
			updated := false
			blocked := false
		wait:
			for {
				select {
				case <-ctx.Done():
					t.Fatal("fallback timed out")
				case err := <-done:
					if mode == "unverified" && err == errLoginUnknown && active.Load() == primary {
						return
					}
					t.Fatalf("connection closed: %v", err)
				case data := <-f.replies:
					line := string(data)
					for _, private := range []string{"private-", "cx-login", "cx-loaded", "cx-account", "cx-continue", refreshMethod} {
						if strings.Contains(line, private) {
							t.Fatal("private RPC exposed to terminal")
						}
					}
					if strings.Contains(line, "account/updated") {
						updated = true
					}
					if mode == "threshold" {
						if strings.Contains(line, "Continuing this chat with spare") {
							f.requests <- packet("logout", "account/logout", nil)
							f.requests <- packet("check", "account/read", nil)
						}
						if strings.Contains(line, `"id":"logout"`) && strings.Contains(line, `"error"`) {
							blocked = true
						}
						if strings.Contains(line, `"id":"check"`) && strings.Contains(line, "spare@example.org") {
							break wait
						}
					} else if strings.Contains(line, `"status":"completed"`) {
						break wait
					}
				}
			}
			cancel()
			<-done
			if mode == "unverified" {
				t.Fatal("continued with unverified login")
			}
			if mode == "threshold" && !blocked {
				t.Fatal("logout could affect the original profile")
			}
			if active.Load() != want {
				t.Fatalf("active = %v, want %s", active.Load(), want)
			}
			exists := func(profile, file string, expected bool) {
				t.Helper()
				_, err := os.Stat(filepath.Join(s.profile(profile), file))
				if (err == nil) != expected || err != nil && !os.IsNotExist(err) {
					t.Errorf("%s/%s: want present=%v, got %v", profile, file, expected, err)
				}
			}
			resumed := mode == "multiple" || mode == "rejected" || mode == "mismatch"
			exists(primary, "live-spare", mode != "multiple")
			exists(primary, "live-backup", mode == "chain")
			exists(primary, "continue.json", !resumed && mode != "threshold")
			exists(want, "resume.json", resumed)
			exists(want, "continue.json", resumed)
			exists(want, "renewed", mode == "refresh" || mode == "changed-login")
			exists(primary, "renewed", false)
			if !resumed && !updated {
				t.Error("missing account change notification")
			}
			before, err := os.Stat(sessionPath(s.profile(primary)))
			if err != nil {
				t.Fatal(err)
			}
			after, err := os.Stat(sessionPath(s.profile(want)))
			if err != nil || !os.SameFile(before, after) {
				t.Fatal("lost shared thread history")
			}
			if fresh, err := load(); err != nil || fresh.Selected != primary {
				t.Fatal("saved profile changed")
			}
			for _, file := range []string{"accounts.json", "automation.log"} {
				data, err := os.ReadFile(filepath.Join(s.root, file))
				if err != nil || strings.Contains(string(data), "private-") {
					t.Errorf("missing or unsafe %s: %v", file, err)
				}
			}
		})
	}
}
