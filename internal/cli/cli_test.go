package cli

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/yhagus/cx/internal/privatefile"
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
		if err := Run(args); err != nil {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"FIRST", "../x", "-y", "desktop"} {
		if err := Run([]string{"add", bad}); err == nil {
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
	if err := Run([]string{"remove", "second"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"add", "second"}); err == nil || !strings.Contains(err.Error(), "cx restore second") {
		t.Fatalf("expected restore instructions, got %v", err)
	}
	if err := Run([]string{"restore", "second"}); err != nil {
		t.Fatal(err)
	}
	s, err = load()
	if err != nil {
		t.Fatal(err)
	}
	if s.index("second") < 0 || s.Selected != primary {
		t.Fatal("expected restored profile with desktop still selected")
	}
	if _, err := os.Stat(filepath.Join(dir, "login-called")); err != nil {
		t.Fatal(err)
	}
}

func TestAddOccupiedPath(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	dir := filepath.Join(home, ".cx", "profiles")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	names := []string{"file"}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(home, filepath.Join(dir, "link")); err != nil {
			t.Fatal(err)
		}
		names = append(names, "link")
	}
	for _, name := range names {
		if err := Run([]string{"add", name}); err == nil || strings.Contains(err.Error(), "cx restore") {
			t.Errorf("expected a filesystem error for %s, got %v", name, err)
		}
	}
}

func TestDeleteProfile(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	stubCodex(t, home)
	shared := filepath.Join(home, ".codex", "skills", "example")
	if err := privatefile.Write(shared, []byte("keep")); err != nil {
		t.Fatal(err)
	}
	command := func(op, name string) {
		t.Helper()
		if err := Run([]string{op, name}); err != nil {
			t.Fatalf("%s %s: %v", op, name, err)
		}
	}
	command("add", "work")
	command("add", "spare")
	command("use", "work")
	command("delete", "work")
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Selected != primary || s.index("work") >= 0 || s.index("spare") < 0 {
		t.Fatalf("unexpected state after deletion: %+v", s)
	}
	command("use", "spare")
	command("add", "work")
	command("remove", "work")
	command("delete", "work")
	if _, err := os.Lstat(s.profile("work")); !os.IsNotExist(err) {
		t.Fatalf("expected profile directory to be gone, got %v", err)
	}
	if err := Run([]string{"restore", "work"}); err == nil {
		t.Fatal("restored deleted profile")
	}
	command("add", "work")
	for _, name := range []string{"../profiles", "missing"} {
		if err := Run([]string{"delete", name}); err == nil {
			t.Errorf("accepted delete %q", name)
		}
	}
	s, err = load()
	if err != nil {
		t.Fatal(err)
	}
	if s.Selected != "spare" {
		t.Fatal("deleting an unregistered profile changed selection")
	}
	if data, err := os.ReadFile(shared); err != nil || string(data) != "keep" {
		t.Fatalf("shared desktop file changed: %q, %v", data, err)
	}
}

func TestDeleteRefusesSymlinkedProfilesDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks may require extra privileges")
	}
	home := t.TempDir()
	setHome(t, home)
	if err := os.Mkdir(filepath.Join(home, ".cx"), 0700); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	if err := os.Mkdir(filepath.Join(outside, "work"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, ".cx", "profiles")); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"delete", "work"}); err == nil {
		t.Fatal("accepted symlinked profiles directory")
	}
	if _, err := os.Stat(filepath.Join(outside, "work")); err != nil {
		t.Fatal(err)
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
	if err := Run([]string{"add", "work"}); err == nil || !strings.Contains(err.Error(), "cx login work") {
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
	if err := Run([]string{"add", "work"}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := Run([]string{"quota"}); err != nil {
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
	if err := Run([]string{"quota"}); err != nil {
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
			if err := Run(os.Args[1:]); err != nil {
				fmt.Fprintln(os.Stderr, "cx:", err)
				os.Exit(1)
			}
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
	if len(os.Args) == 2 && os.Args[1] == "logout" {
		if os.Remove(filepath.Join(os.Getenv("CODEX_HOME"), "auth.json")) != nil {
			os.Exit(1)
		}
		os.Exit(0)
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
		if strings.Contains(response, `"id":2`) {
			if data, err := os.ReadFile("auth-error"); err == nil {
				fmt.Printf(`{"id":2,"error":{"message":%q}}`+"\n", string(data))
				os.Exit(0)
			}
		}
		if response != "" {
			fmt.Println(response)
		}
	}
}

func TestAccountGroupsPreservePriority(t *testing.T) {
	s := state{Selected: "work", Accounts: []account{{Name: "work"}, {Name: primary}, {Name: "spare"}}}
	var out strings.Builder
	s.writeAccounts(&out, false)
	want := "DESKTOP\nd1  desktop · unknown\nOTHER ACCOUNTS\n 1  work [selected] · unknown\n 2  spare · unknown\n"
	if out.String() != want {
		t.Fatalf("unexpected account groups:\n%s", out.String())
	}
	out.Reset()
	s.writeAccounts(&out, true)
	if out.String() != "work · unknown\n" {
		t.Fatalf("unexpected compact status: %q", out.String())
	}
}

func TestMeterResetCountdown(t *testing.T) {
	now := time.Unix(1000, 0)
	s := &state{}
	for _, tc := range []struct {
		minutes int64
		want    string
	}{
		{3065, "2d 3h 5m"},
		{1440, "1d"},
		{1439, "23h 59m"},
		{60, "1h"},
		{59, "59m"},
		{0, "0m"},
		{-1, "0m"},
	} {
		w := window{Minutes: 10080, Reset: now.Unix() + tc.minutes*60}
		if got := s.meter(w, now, false); !strings.HasSuffix(got, "reset "+tc.want) {
			t.Errorf("%d minutes remaining: got %q, want reset %s", tc.minutes, got, tc.want)
		}
	}
}
