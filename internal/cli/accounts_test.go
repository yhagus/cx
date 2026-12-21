package cli

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func accountFixture(t *testing.T) (func(...string), func() *state) {
	t.Helper()
	home := t.TempDir()
	setHome(t, home)
	stubCodex(t, home)
	dir := filepath.Join(home, ".codex")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"auth.json", "AGENTS.md"} {
		if err := os.WriteFile(filepath.Join(dir, file), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return func(args ...string) {
			t.Helper()
			if err := Run(args); err != nil {
				t.Fatalf("%v: %v", args, err)
			}
		}, func() *state {
			t.Helper()
			s, err := load()
			if err != nil {
				t.Fatal(err)
			}
			return s
		}
}

func TestGroupSelectionAndEmptyRegistry(t *testing.T) {
	run, current := accountFixture(t)
	run("auth")
	run("auth", "--desktop")
	run("auth", "work")
	for number, want := range map[string]string{"1": "private", "2": "work", "d1": "desktop", "d2": "private-2"} {
		run("use", number)
		if current().Selected != want {
			t.Fatal(number, want)
		}
	}
	run("up", "2")
	run("up", "2")
	if current().resolve("1") != "work" {
		t.Fatal("number did not follow priority")
	}
	run("remove", "d2")
	run("restore", "private-2")
	run("use", "d1")
	run("delete", "d1")
	if err := Run([]string{"restore", "desktop"}); err == nil {
		t.Fatal("restored deleted login")
	}
	s := current()
	if s.Selected != "work" || s.resolve("d1") != "private-2" {
		t.Fatal(s.Accounts)
	}
	if _, err := os.Stat(filepath.Join(s.profile(primary), "AGENTS.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.profile(primary), "auth.json")); !os.IsNotExist(err) {
		t.Fatal("original credentials retained")
	}
	run("delete", "1")
	run("delete", "1")
	run("delete", "d1")
	run("status")
	run("accounts")
	if err := Run(nil); err == nil || !strings.Contains(err.Error(), "cx auth") {
		t.Fatal(err)
	}
	run("auth", "fresh", "--desktop")
	if current().Selected != "fresh" || current().resolve("d1") != "fresh" {
		t.Fatal(current().Accounts)
	}
}

func TestLegacyAlias(t *testing.T) {
	run, current := accountFixture(t)
	if err := Run([]string{"add", "d1"}); err == nil {
		t.Fatal("reserved alias")
	}
	if err := change(func(s *state) error { s.register("d1", false); return nil }); err != nil {
		t.Fatal(err)
	}
	run("use", "--alias", "d1")
	if current().Selected != "d1" {
		t.Fatal("literal alias")
	}
	run("use", "d1")
	if current().Selected != primary {
		t.Fatal("number")
	}
}

func TestStaleConfirmation(t *testing.T) {
	run, current := accountFixture(t)
	run("auth", "offline")
	run("auth", "expired", "--desktop")
	run("auth", "recovered")
	for name, reason := range map[string]string{"offline": "timeout", "expired": "was revoked", "recovered": "has expired"} {
		message := "Your access token could not be refreshed because your refresh token " + reason + ". Please log out and sign in again."
		if err := os.WriteFile(filepath.Join(current().profile(name), "auth-error"), []byte(message), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := current().deleteStale(bufio.NewScanner(strings.NewReader("n\n")), false); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	current().writeAccounts(&out, false)
	if !strings.Contains(out.String(), "⚠ expired") || strings.Contains(out.String(), "⚠ offline") || strings.Contains(out.String(), " · stale") {
		t.Fatal(out.String())
	}
	if err := os.Remove(filepath.Join(current().profile("recovered"), "auth-error")); err != nil {
		t.Fatal(err)
	}
	run("delete", "--stale", "--yes")
	s := current()
	if s.index("expired") >= 0 || s.index("offline") < 0 || s.index("recovered") < 0 || len(s.Accounts) != 3 {
		t.Fatal(s.Accounts)
	}
}
