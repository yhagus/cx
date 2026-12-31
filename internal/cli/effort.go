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
type modelPreferences struct {
	Model, Desktop, Effort string
	Seen                   map[string]string
	DesktopTier, Tier      string
	SeenTiers              map[string]string
}

type preferenceSync struct {
	modelPreferences
	previous                 modelPreferences
	newestEffort, newestTier time.Time
}

func (p *preferenceSync) save(root, name string) error {
	if name != primary {
		p.Seen[name] = p.Effort
		p.SeenTiers[name] = p.Tier
	}
	data, err := json.Marshal(p.modelPreferences)
	if err != nil {
		return err
	}
	return privatefile.Write(filepath.Join(root, "reasoning-effort.json"), data)
}

func loadPreferences(root string, desktop profileSettings) (*preferenceSync, error) {
	model, base := desktop.Model, desktop.Effort
	p := modelPreferences{
		Model: model, Desktop: base, Effort: base, Seen: map[string]string{},
		DesktopTier: desktop.Tier, Tier: desktop.Tier, SeenTiers: map[string]string{},
	}
	var prev modelPreferences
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
		if prev.Model == model && prev.DesktopTier == desktop.Tier && prev.SeenTiers != nil {
			p.Tier = prev.Tier
		}
	}

	return &preferenceSync{modelPreferences: p, previous: prev}, nil
}

func (p *preferenceSync) observe(name, dir string, src profileSettings) {
	if src.Model != p.Model {
		return
	}
	// Older snapshots have no tier history. Establish a baseline before
	// accepting changes so a stale copy cannot opt users into priority.
	p.SeenTiers[name] = src.Tier
	lastTier, tracked := p.previous.SeenTiers[name]
	tierChanged := tracked && p.previous.Model == p.Model && p.previous.DesktopTier == p.DesktopTier &&
		src.Tier != "" && src.Tier != lastTier

	p.Seen[name] = src.Effort
	last, known := p.previous.Seen[name]
	if !known {
		// Import choices from versions that tracked only the desktop value.
		marker, _ := os.ReadFile(filepath.Join(dir, ".cx-desktop-effort"))
		last = string(marker)
	}
	effortChanged := (known || src.Effort != p.Desktop) && (p.previous.Seen == nil || p.previous.Model == p.Model) &&
		src.Effort != "" && src.Effort != last
	if !tierChanged && !effortChanged {
		return
	}
	f, err := os.Stat(filepath.Join(dir, "config.toml"))
	if err != nil {
		return
	}
	if tierChanged && f.ModTime().After(p.newestTier) {
		p.newestTier = f.ModTime()
		p.Tier = src.Tier
	}
	if effortChanged && f.ModTime().After(p.newestEffort) {
		p.newestEffort = f.ModTime()
		p.Effort = src.Effort
	}
}
