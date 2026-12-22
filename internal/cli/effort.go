package cli

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/yhagus/cx/internal/privatefile"
)

// Seen records what cx last observed or wrote. An unchanged copy on an idle
// profile must not undo a newer choice, even a return to the desktop default.
type effortPreferences struct {
	Model, Desktop, Effort string
	Seen                   map[string]string
}

type effortSync struct {
	effortPreferences
	previous effortPreferences
	newest   time.Time
}

func (p *effortSync) save(root, name string) error {
	if name != primary {
		p.Seen[name] = p.Effort
	}
	data, err := json.Marshal(p.effortPreferences)
	if err != nil {
		return err
	}
	return privatefile.Write(filepath.Join(root, "reasoning-effort.json"), data)
}

func loadEffort(root string, desktop profileSettings) (*effortSync, error) {
	model, base := desktop.Model, desktop.Effort
	p := effortPreferences{Model: model, Desktop: base, Effort: base, Seen: map[string]string{}}
	var prev effortPreferences
	data, err := os.ReadFile(filepath.Join(root, "reasoning-effort.json"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(data, &prev); err != nil {
			return nil, err
		}
		if prev.Model == model && prev.Desktop == base {
			p.Effort = prev.Effort
		}
	}

	return &effortSync{effortPreferences: p, previous: prev}, nil
}

func (p *effortSync) observe(name, dir string, src profileSettings) {
	if src.Model != p.Model {
		return
	}
	p.Seen[name] = src.Effort
	last, known := p.previous.Seen[name]
	if !known {
		// Import choices from versions that tracked only the desktop value.
		marker, _ := os.ReadFile(filepath.Join(dir, ".cx-desktop-effort"))
		last = string(marker)
		if src.Effort == p.Desktop {
			return
		}
	}
	if src.Effort == "" || src.Effort == last || p.previous.Seen != nil && p.previous.Model != p.Model {
		return
	}
	if f, err := os.Stat(filepath.Join(dir, "config.toml")); err == nil && f.ModTime().After(p.newest) {
		p.newest = f.ModTime()
		p.Effort = src.Effort
	}
}
