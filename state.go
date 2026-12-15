package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

const primary = "desktop"
const defaults = `[dashboard]
show_email = false
warning_percent = 20
critical_percent = 10

[warmup]
# cx start sends a short request to eligible standby accounts.
model = "gpt-6.3-astra"
reasoning_effort = "low"
prompt = "Reply with OK."
`

type settings struct {
	Warmup struct {
		Model  string
		Effort string `toml:"reasoning_effort"`
		Prompt string
	}

	Dashboard struct {
		ShowEmail bool `toml:"show_email"`
		Warning   int  `toml:"warning_percent"`
		Critical  int  `toml:"critical_percent"`
	}
}

type state struct {
	Selected string
	Warmed   map[string]int64 `json:",omitempty"`
	Accounts []account
	root     string
	project  string
	prefs    settings
}

var valid = regexp.MustCompile("^[a-z][a-z0-9_-]{0,31}$")

func base() (string, error) {
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".cx"), nil
}

func load() (*state, error) {
	root, err := base()
	if err != nil {
		return nil, err
	}
	s := &state{root: root}
	s.project, err = os.Getwd()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(filepath.Join(root, "accounts.json"))
	if errors.Is(err, os.ErrNotExist) {
		s.Selected = primary
		s.Accounts = []account{{Name: primary}}
	} else if err != nil {
		return nil, err
	} else if err = json.Unmarshal(data, s); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	for _, a := range s.Accounts {
		if !valid.MatchString(a.Name) || seen[a.Name] {
			return nil, errors.New("invalid account registry")
		}
		seen[a.Name] = true
	}
	if !seen[s.Selected] || !seen[primary] {
		return nil, errors.New("missing selected or desktop profile")
	}
	if _, err = toml.Decode(defaults, &s.prefs); err != nil {
		return nil, err
	}
	if _, err = toml.DecodeFile(filepath.Join(root, "config.toml"), &s.prefs); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	w := s.prefs.Warmup
	if strings.TrimSpace(w.Model) == "" || strings.TrimSpace(w.Prompt) == "" || !slices.Contains([]string{"none", "minimal", "low", "medium", "high", "xhigh"}, w.Effort) {
		return nil, errors.New("warmup requires a model, prompt and valid reasoning_effort")
	}
	p := s.prefs.Dashboard
	if p.Critical < 1 || p.Warning < p.Critical || p.Warning > 100 {
		return nil, errors.New("expected 1 <= critical_percent <= warning_percent <= 100")
	}
	return s, nil
}

func write(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".writing-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

func change(fn func(*state) error) error {
	root, err := base()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(root, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = lock(f); err != nil {
		return err
	}
	s, err := load()
	if err != nil {
		return err
	}
	if err = fn(s); err != nil {
		return err
	}
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return write(filepath.Join(root, "accounts.json"), b)
}

func (s *state) profile(name string) string {
	if name == primary {
		return filepath.Join(filepath.Dir(s.root), ".codex")
	}
	return filepath.Join(s.root, "profiles", name)
}

func (s *state) index(name string) int {
	return slices.IndexFunc(s.Accounts, func(a account) bool { return a.Name == name })
}

func edit(op, name string) error {
	if !valid.MatchString(name) {
		return errors.New("use a lowercase alias starting with a letter, up to 32 characters")
	}
	return change(func(s *state) error {
		i := s.index(name)
		if op == "restore" {
			if i >= 0 {
				return errors.New("already registered")
			}
			info, err := os.Lstat(s.profile(name))
			if err != nil {
				return err
			}
			if !info.IsDir() {
				return errors.New("expected profile directory")
			}
			s.Accounts = append(s.Accounts, account{Name: name})
			return nil
		}
		if op == "add" {
			if i >= 0 {
				return errors.New("alias already registered")
			}
			dir := s.profile(name)
			if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
				return err
			}
			if err := os.Mkdir(dir, 0700); err != nil {
				if errors.Is(err, os.ErrExist) {
					if info, statErr := os.Lstat(dir); statErr == nil && info.IsDir() {
						return fmt.Errorf("profile %s already exists on disk. Run cx restore %s to reuse it or choose a different alias for a new profile", name, name)
					}
				}
				return fmt.Errorf("create new profile: %w", err)
			}
			for _, item := range []string{"AGENTS.md", "skills", "agents"} {
				src := filepath.Join(s.profile(primary), item)
				if _, err := os.Stat(src); errors.Is(err, os.ErrNotExist) {
					continue
				} else if err != nil {
					return err
				}
				if err := os.Symlink(src, filepath.Join(dir, item)); err != nil {
					if runtime.GOOS == "windows" {
						fmt.Fprintf(os.Stderr, "cx: could not link %s: %v\n", item, err)
						continue
					}
					return err
				}
			}
			s.Accounts = append(s.Accounts, account{Name: name})
			return nil
		}
		if i < 0 && op != "delete" {
			return errors.New("unknown alias")
		}
		switch op {
		case "remove", "delete":
			if name == primary {
				return errors.New("desktop is protected")
			}
			if op == "delete" {
				err := deleteProfileDir(s.profile(name))
				if err != nil && !(i >= 0 && errors.Is(err, os.ErrNotExist)) {
					return err
				}
				if i < 0 {
					return nil
				}
			}
			s.Accounts = slices.Delete(s.Accounts, i, i+1)
			if s.Selected == name {
				s.Selected = primary
			}
		case "use":
			s.Selected = name
		case "up", "down":
			j := i + 1
			if op == "up" {
				j = i - 1
			}
			if j >= 0 && j < len(s.Accounts) {
				s.Accounts[i], s.Accounts[j] = s.Accounts[j], s.Accounts[i]
			}
		}
		return nil
	})
}

func deleteProfileDir(dir string) error {
	for _, path := range []string{filepath.Dir(dir), dir} {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("expected profile directory at %s", path)
		}
	}
	return os.RemoveAll(dir)
}

func (s *state) environment(name string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		return key == "CODEX_HOME" || key == "OPENAI_API_KEY" || key == "CODEX_API_KEY" || key == "CODEX_THREAD_ID"
	})
	return append(env, "CODEX_HOME="+s.profile(name))
}
