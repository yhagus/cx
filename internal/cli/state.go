package cli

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

	"github.com/yhagus/cx/internal/mcp"
	"github.com/yhagus/cx/internal/platform"
	"github.com/yhagus/cx/internal/preferences"
	"github.com/yhagus/cx/internal/privatefile"
)

const primary = "desktop"

type state struct {
	RemovedDesktop map[string]bool `json:",omitempty"`
	Selected       string
	Warmed         map[string]int64 `json:",omitempty"`
	Accounts       []account
	root           string
	project        string
	desktopEffort  string
	desktopTier    string
	mcp            mcp.Config
	prefs          preferences.Config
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
	if !seen[s.Selected] && (len(s.Accounts) != 0 || s.Selected != "") {
		return nil, errors.New("missing selected profile")
	}
	s.prefs, err = preferences.Load(root)
	if err != nil {
		return nil, err
	}
	return s, nil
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
	if err = platform.Lock(f); err != nil {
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
	return privatefile.Write(filepath.Join(root, "accounts.json"), b)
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
		if op == "add" && (name == primary || numbered.MatchString(name)) {
			return errors.New("reserved alias")
		}
		if op == "restore" {
			if name == primary && !s.RemovedDesktop[name] {
				return errors.New("no removed desktop login to restore")
			}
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
			s.register(name, s.RemovedDesktop[name])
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
			s.shareSettingsOrWarn(name)
			s.register(name, false)
			return nil
		}
		if i < 0 && op != "delete" {
			return errors.New("unknown alias")
		}
		switch op {
		case "remove", "delete":
			return s.drop(name, op == "delete")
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
