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
	"github.com/yhagus/cx/internal/privatefile"
)

// Link only configuration resources. Never link the whole Codex home, which
// also holds login credentials, session history and runtime databases.
func (s *state) shareSettings(name string) error {
	if name == primary {
		return nil
	}
	desktop, profile := s.profile(primary), s.profile(name)
	for _, item := range []string{"AGENTS.md", "AGENTS.override.md", "skills", "agents", "rules", "prompts", "hooks.json"} {
		src, dst := filepath.Join(desktop, item), filepath.Join(profile, item)
		if err := linkSettings(src, dst); err != nil {
			return err
		}
	}

	data, err := os.ReadFile(filepath.Join(desktop, "config.toml"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	path := filepath.Join(profile, "config.toml")
	current, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var config map[string]any
	if _, err := toml.Decode(string(data), &config); err != nil {
		return errors.New("invalid desktop config.toml")
	}
	exists := err == nil
	// Distinguish an inherited setting from a choice saved by Codex.
	marker := filepath.Join(profile, ".cx-desktop-effort")
	last, readErr := os.ReadFile(marker)
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		return readErr
	}
	inherited, _ := config["model_reasoning_effort"].(string)
	if exists && !bytes.Equal(current, data) {
		data, err = keepProfileSettings(data, current, profile, config, string(last))
		if err != nil {
			return err
		}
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
	if inherited != string(last) {
		return privatefile.Write(marker, []byte(inherited))
	}
	return nil
}

func keepProfileSettings(data, current []byte, profile string, desktop map[string]any, lastEffort string) ([]byte, error) {
	var local struct {
		Model  string
		Effort string `toml:"model_reasoning_effort"`
		Hooks  struct {
			State map[string]map[string]any
		}
	}
	if _, err := toml.Decode(string(current), &local); err != nil {
		// As before, replace an invalid profile config after backing it up.
		return data, nil
	}
	model, _ := desktop["model"].(string)
	if local.Model == model && local.Effort != "" && local.Effort != lastEffort && local.Effort != desktop["model_reasoning_effort"] {
		desktop["model_reasoning_effort"] = local.Effort
		var buf bytes.Buffer
		if err := toml.NewEncoder(&buf).Encode(desktop); err != nil {
			return nil, fmt.Errorf("encode profile reasoning effort: %w", err)
		}
		data = buf.Bytes()
	}

	// Codex keys approvals by the path it opened, even for symlinked hooks.
	// Keep only this profile's entries, without translating or granting trust.
	hooks, _ := desktop["hooks"].(map[string]any)
	shared, _ := hooks["state"].(map[string]any)
	prefix := filepath.Join(profile, "hooks.json") + ":"
	out := bytes.NewBuffer(data)
	for _, key := range slices.Sorted(maps.Keys(local.Hooks.State)) {
		if !strings.HasPrefix(key, prefix) || shared[key] != nil {
			continue
		}
		fmt.Fprintf(out, "\n[%s]\n", toml.Key{"hooks", "state", key}.String())
		if err := toml.NewEncoder(out).Encode(local.Hooks.State[key]); err != nil {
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
