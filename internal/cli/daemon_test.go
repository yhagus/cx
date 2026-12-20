package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/yhagus/cx/internal/privatefile"
)

func TestDaemonLifecycle(t *testing.T) {
	s := automationHome(t)
	t.Setenv("APPDATA", s.root)
	t.Setenv("XDG_CONFIG_HOME", s.root)
	entry, err := loginPath()
	if err != nil {
		t.Fatal(err)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := func(args ...string) {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.WaitDelay = 5 * time.Second
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v: %v %s", args, err, out)
		}
	}
	t.Cleanup(func() { command("daemon", "stop") })
	command("start")
	command("start")
	if _, err := os.Stat(entry); err != nil {
		t.Fatal(err)
	}
	command("daemon", "status")
	path := filepath.Join(s.profile("spare"), "requests")
	for deadline := time.Now().Add(8 * time.Second); ; {
		if data, err := os.ReadFile(path); err == nil && len(data) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no background warm-up")
		}
		time.Sleep(25 * time.Millisecond)
	}
	if running, err := daemonRunning(s.root); !running || err != nil {
		t.Fatalf("launcher exited, daemon missing: %v", err)
	}
	current, err := load()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range current.Accounts {
		if _, err := os.Stat(filepath.Join(s.profile(a.Name), "renewed")); err != nil || a.Checked == 0 {
			t.Fatalf("%s missing renewal or quota: %v", a.Name, err)
		}
	}
	for _, name := range []string{primary, "duplicate"} {
		if _, err := os.Stat(filepath.Join(s.profile(name), "requests")); !os.IsNotExist(err) {
			t.Fatalf("warmed active login %s", name)
		}
	}
	// Simulate logout by stopping the worker without unregistering it.
	mode := filepath.Join(s.root, "daemon.mode")
	data, err := os.ReadFile(mode)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(mode); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; {
		if running, err := daemonRunning(s.root); err == nil && !running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker still running")
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err = privatefile.Write(mode, data); err != nil {
		t.Fatal(err)
	}
	renewed := filepath.Join(s.profile(primary), "renewed")
	if err = os.Remove(renewed); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	command("daemon", "login")
	for deadline := time.Now().Add(5 * time.Second); ; {
		if _, err := os.Stat(renewed); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("login worker did not find Codex")
		}
		time.Sleep(25 * time.Millisecond)
	}
	if err := os.WriteFile(filepath.Join(s.root, "config.toml"), []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	command("quit")
	if _, err := os.Stat(entry); !os.IsNotExist(err) {
		t.Fatal("login entry remains after quit")
	}
	command("daemon", "login")
	if running, err := daemonRunning(s.root); running || err != nil {
		t.Fatalf("quit failed: %v", err)
	}
}

func TestDaemonRefreshWithoutOwner(t *testing.T) {
	s := automationHome(t)
	if err := os.Remove(s.profile(primary)); err != nil {
		t.Fatal(err)
	}
	s.maintain(t.Context())
	if _, err := os.Stat(filepath.Join(s.profile("spare"), "renewed")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(s.profile("spare"), "requests")); !os.IsNotExist(err) {
		t.Fatal("unsafe warm-up without owner")
	}
}
