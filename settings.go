package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"github.com/BurntSushi/toml"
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
	if err == nil && bytes.Equal(current, data) {
		return nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var config map[string]any
	if _, err := toml.Decode(string(data), &config); err != nil {
		return errors.New("invalid desktop config.toml")
	}
	if err == nil {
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
	return write(path, data)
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
