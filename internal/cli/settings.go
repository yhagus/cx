package cli

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/yhagus/cx/internal/platform"
	"github.com/yhagus/cx/internal/privatefile"
)

// Link only configuration resources. Never link the whole Codex home, which
// also holds login credentials, session history and runtime databases.
func (s *state) shareSettings(name string) error {
	desktop, profile := s.profile(primary), s.profile(name)
	if name != primary {
		for _, item := range []string{"AGENTS.md", "AGENTS.override.md", "skills", "agents", "rules", "prompts", "hooks.json"} {
			src, dst := filepath.Join(desktop, item), filepath.Join(profile, item)
			if err := linkSettings(src, dst); err != nil {
				return err
			}
		}
	}

	data, err := os.ReadFile(filepath.Join(desktop, "config.toml"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var config map[string]any
	if _, err := toml.Decode(string(data), &config); err != nil {
		return errors.New("invalid desktop config.toml")
	}
	// Syncs also happen outside the account registry lock, including from
	// simultaneous terminals. Serialize preference snapshots with their writes.
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(s.root, "settings.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := platform.Lock(lock); err != nil {
		return err
	}

	path := filepath.Join(profile, "config.toml")
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	exists := err == nil
	prefs, local, err := s.sharedPreferences(name, data, current)
	if err != nil {
		return err
	}
	if name == primary {
		// Leave the desktop config untouched and pass the preference at launch.
		s.desktopEffort = ""
		if prefs.Effort != prefs.Desktop {
			s.desktopEffort = prefs.Effort
		}
		s.desktopTier = ""
		if prefs.Tier != prefs.DesktopTier {
			s.desktopTier = prefs.Tier
		}
		return prefs.save(s.root, name)
	}
	data, err = keepProfileSettings(data, profile, config, prefs.Effort, prefs.Tier, local)
	if err != nil {
		return err
	}
	changed := !exists || !bytes.Equal(current, data)
	if exists && changed {
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("refusing to replace non-regular file %s", path)
		}
		// write replaces the file atomically, leaving the original inode intact.
		if err := os.Link(path, path+".before-cx"); err != nil && !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("back up profile config: %w", err)
		}
	}
	if changed {
		if err := privatefile.Write(path, data); err != nil {
			return err
		}
	}
	return prefs.save(s.root, name)
}

type profileSettings struct {
	Model  string
	Effort string `toml:"model_reasoning_effort"`
	Tier   string `toml:"service_tier"`
	Hooks  struct{ State map[string]map[string]any }
}

func (s *state) sharedPreferences(name string, desktop, current []byte) (*preferenceSync, map[string]map[string]any, error) {
	var source profileSettings
	if _, err := toml.Decode(string(desktop), &source); err != nil {
		return nil, nil, errors.New("invalid desktop preferences")
	}
	p, err := loadPreferences(s.root, source)
	if err != nil {
		return nil, nil, err
	}
	var target profileSettings
	if _, err := toml.Decode(string(current), &target); err != nil {
		target = profileSettings{}
	}
	local := target.Hooks.State
	if local == nil {
		local = map[string]map[string]any{}
	}
	dst := filepath.Join(s.profile(name), "hooks.json")
	desktopHooks := filepath.Join(s.profile(primary), "hooks.json")
	shared, _ := os.Stat(desktopHooks)
	if name == primary || !sameHooks(shared, dst) {
		shared = nil
	} else {
		addHookApprovals(local, source, desktopHooks, dst)
	}

	for _, a := range s.Accounts {
		if a.Name == primary {
			continue
		}
		dir := s.profile(a.Name)
		path := filepath.Join(dir, "config.toml")
		src := target
		if a.Name != name {
			src = profileSettings{}
			if _, err := toml.DecodeFile(path, &src); err != nil {
				continue
			}
			hooks := filepath.Join(dir, "hooks.json")
			if sameHooks(shared, hooks) {
				addHookApprovals(local, src, hooks, dst)
			}
		}
		p.observe(a.Name, dir, src)
	}
	return p, local, nil
}

func sameHooks(shared os.FileInfo, path string) bool {
	if shared == nil || !shared.Mode().IsRegular() {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && os.SameFile(shared, info)
}

// Only translate keys for the same shared hooks.json. Codex validates the
// original hashes against the current hook. Never manufacture a new hash.
func addHookApprovals(local map[string]map[string]any, src profileSettings, from, to string) {
	for key, state := range src.Hooks.State {
		suffix, ok := strings.CutPrefix(key, from+":")
		dst := to + ":" + suffix
		hash, _ := state["trusted_hash"].(string)
		if !ok || suffix == "" || local[dst] != nil || hash == "" || state["enabled"] == false {
			continue
		}
		entry := map[string]any{"trusted_hash": hash}
		if content, ok := state["trusted_content_hash"].(string); ok {
			entry["trusted_content_hash"] = content
		}
		local[dst] = entry
	}
}

func keepProfileSettings(data []byte, profile string, desktop map[string]any, effort, tier string, local map[string]map[string]any) ([]byte, error) {
	changed := false
	if tier != "" && tier != desktop["service_tier"] {
		desktop["service_tier"] = tier
		changed = true
	}
	if effort != "" && effort != desktop["model_reasoning_effort"] {
		desktop["model_reasoning_effort"] = effort
		changed = true
	}
	if changed {
		var buf bytes.Buffer
		if err := toml.NewEncoder(&buf).Encode(desktop); err != nil {
			return nil, fmt.Errorf("encode profile preferences: %w", err)
		}
		data = buf.Bytes()
	}

	// Codex keys approvals by the path it opened, even for symlinked hooks.
	hooks, _ := desktop["hooks"].(map[string]any)
	shared, _ := hooks["state"].(map[string]any)
	prefix := filepath.Join(profile, "hooks.json") + ":"
	out := bytes.NewBuffer(data)
	for _, key := range slices.Sorted(maps.Keys(local)) {
		if !strings.HasPrefix(key, prefix) || shared[key] != nil {
			continue
		}
		fmt.Fprintf(out, "\n[%s]\n", toml.Key{"hooks", "state", key}.String())
		if err := toml.NewEncoder(out).Encode(local[key]); err != nil {
			return nil, fmt.Errorf("encode profile hook state: %w", err)
		}
	}
	if out.Len() != len(data) {
		var check map[string]any
		if _, err := toml.Decode(out.String(), &check); err != nil {
			return nil, errors.New("cannot merge profile hook state into desktop config")
		}
	}
	return out.Bytes(), nil
}

func (s *state) shareSettingsOrWarn(name string) {
	if err := s.shareSettings(name); err != nil {
		fmt.Fprintln(os.Stderr, "cx: shared settings not copied:", err)
	}
}

// Keep local overrides. If a profile already has an agents or skills
// directory, expose missing desktop entries without replacing local files.
func linkSettings(src, dst string) error {
	source, err := os.Stat(src)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	target, err := os.Lstat(dst)
	if errors.Is(err, os.ErrNotExist) {
		return linkMissing(src, dst)
	}
	if err != nil {
		return err
	}
	if !source.IsDir() || !target.IsDir() || os.SameFile(source, target) {
		return nil
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if err := linkMissing(filepath.Join(src, name), filepath.Join(dst, name)); err != nil {
			return err
		}
	}
	return nil
}

func linkMissing(src, dst string) error {
	if err := os.Symlink(src, dst); err != nil && !errors.Is(err, os.ErrExist) {
		if runtime.GOOS == "windows" {
			fmt.Fprintf(os.Stderr, "cx: could not link %s: %v\n", src, err)
			return nil
		}
		return err
	}
	return nil
}
