package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var numbered = regexp.MustCompile("^d?[0-9]+$")
var errStale = errors.New("sign-in expired or revoked")

func permanentFailure(message string) bool {
	for _, reason := range []string{"has expired", "was already used", "was revoked"} {
		if strings.HasSuffix(message, "Your access token could not be refreshed because your refresh token "+reason+". Please log out and sign in again.") {
			return true
		}
	}
	return false
}

func (a account) desktop() bool { return a.Desktop || a.Name == primary }

func (s *state) number(i int) string {
	desktop := s.Accounts[i].desktop()
	n := 0
	for _, a := range s.Accounts[:i+1] {
		if a.desktop() == desktop {
			n++
		}
	}
	if desktop {
		return "d" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

func (s *state) resolve(number string) string {
	for i, a := range s.Accounts {
		if s.number(i) == number {
			return a.Name
		}
	}
	return ""
}

func (s *state) register(name string, desktop bool) {
	s.Accounts = append(s.Accounts, account{Name: name, Desktop: desktop})
	delete(s.RemovedDesktop, name)
	if s.Selected == "" {
		s.Selected = name
	}
}

func (s *state) drop(name string, permanent bool) error {
	i := s.index(name)
	if permanent {
		if name == primary {
			if i < 0 && !s.RemovedDesktop[name] {
				return errors.New("desktop is not registered")
			}
			cmd := exec.Command("codex", "logout")
			cmd.Env = s.environment(name)
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("desktop logout: %w", err)
			}
		} else {
			err := deleteProfileDir(s.profile(name))
			if err != nil && !(i >= 0 && errors.Is(err, os.ErrNotExist)) {
				return err
			}
		}
		delete(s.RemovedDesktop, name)
	} else if i >= 0 && s.Accounts[i].desktop() {
		if s.RemovedDesktop == nil {
			s.RemovedDesktop = map[string]bool{}
		}
		s.RemovedDesktop[name] = true
	}
	if i < 0 {
		return nil
	}
	s.Accounts = slices.Delete(s.Accounts, i, i+1)
	if s.Selected == name {
		s.Selected = ""
		if len(s.Accounts) > 0 {
			s.Selected = s.Accounts[0].Name
		}
	}
	return nil
}

func (s *state) deleteStale(in *bufio.Scanner, yes bool) error {
	var names []string
	for i, r := range s.checkQuotas(context.Background(), true) {
		if errors.Is(r.err, errStale) {
			names = append(names, r.row.Name)
		} else if r.err != nil {
			fmt.Fprintf(os.Stderr, "Skipping unverified account %s: %v\n", s.Accounts[i].Name, r.err)
		}
	}
	if len(names) == 0 {
		fmt.Println("No confirmed stale accounts.")
		return nil
	}
	fmt.Println("Permanently delete these profiles and their local data (shared desktop files are preserved):", strings.Join(names, ", "))
	if !yes {
		fmt.Print("Continue? [y/N] ")
		if !in.Scan() {
			return in.Err()
		}
		switch strings.ToLower(strings.TrimSpace(in.Text())) {
		case "y", "yes":
		default:
			return nil
		}
	}
	for _, name := range names {
		err := change(func(current *state) error {
			i := current.index(name)
			if i < 0 || !current.Accounts[i].Stale {
				return nil
			}
			// A login may have changed while the confirmation prompt was open.
			_, _, err := current.readQuota(context.Background(), name, true)
			if !errors.Is(err, errStale) {
				current.Accounts[i].Stale = false
				fmt.Println("Skipped", name)
				return nil
			}
			return current.drop(name, true)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

var invalidAliasChars = regexp.MustCompile("[^a-z0-9_-]+")

func (s *state) freeAlias(email string) (string, error) {
	base, _, _ := strings.Cut(strings.ToLower(email), "@")
	base = strings.Trim(invalidAliasChars.ReplaceAllString(base, "-"), "-_")
	if base == "" {
		base = "account"
	}
	if base[0] < 'a' || base == primary || numbered.MatchString(base) {
		base = "account-" + base
	}
	for n := 1; ; n++ {
		suffix := ""
		if n > 1 {
			suffix = "-" + strconv.Itoa(n)
		}
		name := base[:min(len(base), 32-len(suffix))] + suffix
		if s.index(name) >= 0 {
			continue
		}
		if _, err := os.Lstat(s.profile(name)); errors.Is(err, os.ErrNotExist) {
			return name, nil
		} else if err != nil {
			return "", err
		}
	}
}

func (s *state) auth(args []string) error {
	desktop := false
	name := ""
	for _, arg := range args {
		if arg == "--desktop" && !desktop {
			desktop = true
			continue
		}
		if name != "" || !valid.MatchString(arg) || arg == primary || numbered.MatchString(arg) {
			return errors.New("usage: cx auth [NAME] [--desktop] (numbered aliases are reserved)")
		}
		name = arg
	}
	if name != "" && s.index(name) >= 0 {
		return errors.New("alias already registered")
	}
	root := filepath.Join(s.root, "profiles")
	if err := os.MkdirAll(root, 0700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(root, ".login-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Base(dir)
	cmd := exec.Command("codex", "login")
	cmd.Env = s.environment(tmp)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err = cmd.Run(); err != nil {
		return err
	}
	email := ""
	if name == "" {
		_, email, _ = s.readQuota(context.Background(), tmp, false)
		if email == "" {
			return errors.New("cannot determine alias, retry cx auth with a name")
		}
	}
	err = change(func(current *state) error {
		if name == "" {
			alias, e := current.freeAlias(email)
			if e != nil {
				return e
			}
			name = alias
		}
		dst := current.profile(name)
		if current.index(name) >= 0 {
			return errors.New("alias already registered")
		}
		if _, e := os.Lstat(dst); !errors.Is(e, os.ErrNotExist) {
			return errors.New("profile path unavailable, choose another alias")
		}
		if e := os.Rename(dir, dst); e != nil {
			return e
		}
		current.shareSettingsOrWarn(name)
		current.register(name, desktop)
		return nil
	})
	if err == nil {
		fmt.Println("Authenticated", name)
	}
	return err
}
