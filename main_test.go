package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

func TestQuota(t *testing.T) {
	now := time.Unix(5000, 0)
	for _, tc := range []struct {
		name       string
		age, reset int64
		used       float64
		failed, ok bool
	}{
		{"current", 1, 5010, 90, false, true}, {"expired", 1, 4999, 10, false, false}, {"old", 901, 5200, 2, false, false}, {"failure", 3, 5200, 2, true, false}, {"empty", 1, 5500, 100, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := account{Checked: 5000 - tc.age, Failed: tc.failed, Limits: limits{Primary: &window{Used: tc.used, Reset: tc.reset, Minutes: 300}}}
			if got := a.available(now); got != tc.ok {
				t.Errorf("available = %t, want %t", got, tc.ok)
			}
		})
	}
}

func TestProfiles(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	stubCodex(t, home)
	for _, args := range [][]string{{"add", "first"}, {"add", "second"}, {"use", "second"}, {"up", "second"}} {
		if err := run(args); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"FIRST", "../x", "-y", "desktop"} {
		if err := run([]string{"add", bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Selected != "second" || s.Accounts[1].Name != "second" {
		t.Fatalf("unexpected selection %+v", s)
	}
	dir := s.profile("second")
	for _, name := range []string{"first", "second"} {
		if _, err := os.Stat(filepath.Join(s.profile(name), "login-called")); err != nil {
			t.Fatal(err)
		}
	}
	if err := run([]string{"remove", "second"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"add", "second"}); err == nil {
		t.Error("silently reused removed profile")
	}
}

func TestCheckpoint(t *testing.T) {
	setHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.saveNote("task", "finish tests"); err != nil {
		t.Fatal(err)
	}
	if err := s.saveNote("task", "token=private"); err == nil {
		t.Fatal("accepted secret")
	}
	b, err := os.ReadFile(s.notePath("task"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "finish tests") {
		t.Error("lost prior checkpoint")
	}
	other := filepath.Join(t.TempDir(), "other")
	if err := os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(other)
	s, err = load()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(s.notePath("task")); !os.IsNotExist(err) {
		t.Error("cross-project checkpoint")
	}
}

func stubCodex(t *testing.T, home string) string {
	t.Helper()
	t.Setenv("PATH", home)
	stub := filepath.Join(home, "codex")
	if runtime.GOOS == "windows" {
		stub += ".exe"
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stub, data, 0700); err != nil {
		t.Fatal(err)
	}
	return stub
}

func TestAddLoginFailure(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	t.Setenv("PATH", home)
	if err := run([]string{"add", "work"}); err == nil || !strings.Contains(err.Error(), "cx login work") {
		t.Fatalf("expected login retry instructions, got %v", err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if s.index("work") < 0 || s.Selected != primary {
		t.Fatalf("unexpected profiles after failed login: %+v", s)
	}
}

func TestRefreshAndCache(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	stub := stubCodex(t, home)
	t.Setenv("OPENAI_API_KEY", "do-not-inherit")
	if err := run([]string{"add", "work"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"quota"}); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range s.Accounts {
		if !a.available(time.Now()) {
			t.Fatalf("missing quota for %s", a.Name)
		}
	}
	b, err := os.ReadFile(filepath.Join(s.root, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "private@example") {
		t.Error("cached private email")
	}
	if err := os.Remove(stub); err != nil {
		t.Fatal(err)
	}
	if err := run([]string{"quota"}); err != nil {
		t.Fatal(err)
	}
	s, err = load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Accounts[0].available(time.Now()) || s.Accounts[0].Limits.Primary == nil {
		t.Error("failed refresh must retain stale data")
	}
}

func TestOrder(t *testing.T) {
	now := time.Now()
	fresh := account{Name: "work", Checked: now.Unix(), Limits: limits{Primary: &window{Minutes: 60, Reset: now.Unix() + 100}}}
	stale := fresh
	stale.Failed = true
	stale.Name = "old"
	s := state{Selected: primary, Accounts: []account{{Name: primary}, stale, fresh}}
	if got := s.firstAvailable(now); got != "work" {
		t.Errorf("firstAvailable = %q, want work", got)
	}
}

func TestMain(m *testing.M) {
	if os.Getenv("CX_TEST_AUTOMATION") == "1" && len(os.Args) > 1 {
		if os.Args[1] == "daemon" || os.Args[1] == "quit" || os.Args[1] == "start" {
			main()
			os.Exit(0)
		}
		if os.Args[1] == "app-server" {
			fakeServer()
			os.Exit(0)
		}
		if os.Args[1] == "exec" {
			fakeWarm()
			os.Exit(0)
		}
	}
	if len(os.Args) == 2 && os.Args[1] == "login" {
		if os.Getenv("OPENAI_API_KEY") != "" || os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "login-called"), nil, 0600) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	if len(os.Args) != 2 || os.Args[1] != "app-server" {
		os.Exit(m.Run())
	}
	if os.Getenv("OPENAI_API_KEY") != "" {
		os.Exit(1)
	}
	dir, err := os.Stat(os.Getenv("CODEX_HOME"))
	cwd, cwdErr := os.Stat(".")
	if err != nil || cwdErr != nil || !os.SameFile(dir, cwd) {
		os.Exit(2)
	}
	in := bufio.NewScanner(os.Stdin)
	for _, response := range []string{
		`{"id":1,"result":{}}`, "",
		`{"id":2,"result":{"account":{"type":"chatgpt","email":"private@example.org","planType":"plus"}}}`,
		`{"method":"unrelated"}` + "\n" + `{"id":3,"result":{"rateLimits":{"primary":{"usedPercent":35,"windowDurationMins":300,"resetsAt":4102444800}}}}`,
	} {
		if !in.Scan() {
			os.Exit(3)
		}
		if response != "" {
			fmt.Println(response)
		}
	}
}
