// Package preferences owns the user-editable cx config.toml.
package preferences

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/yhagus/cx/internal/privatefile"
)

const defaults = `[dashboard]
show_email = false
warning_percent = 20
critical_percent = 10

[fallback]
# Switch at this percent remaining in either quota window (0-80).
threshold_percent = 0

[warmup]
# cx start sends a short request to eligible standby accounts.
model = "gpt-6.3-astra"
reasoning_effort = "low"
prompt = "Reply with OK."
`

type Config struct {
	Fallback struct {
		Threshold int `toml:"threshold_percent"`
	}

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

func Load(root string) (Config, error) {
	var cfg Config
	var err error
	if _, err = toml.Decode(defaults, &cfg); err != nil {
		return Config{}, err
	}
	if _, err = toml.DecodeFile(filepath.Join(root, "config.toml"), &cfg); err != nil && !errors.Is(err, os.ErrNotExist) {
		return Config{}, err
	}
	if err := validateThreshold(cfg.Fallback.Threshold); err != nil {
		return Config{}, err
	}
	w := cfg.Warmup
	if strings.TrimSpace(w.Model) == "" || strings.TrimSpace(w.Prompt) == "" || !slices.Contains([]string{"none", "minimal", "low", "medium", "high", "xhigh"}, w.Effort) {
		return Config{}, errors.New("warmup requires a model, prompt and valid reasoning_effort")
	}
	p := cfg.Dashboard
	if p.Critical < 1 || p.Warning < p.Critical || p.Warning > 100 {
		return Config{}, errors.New("expected 1 <= critical_percent <= warning_percent <= 100")
	}
	return cfg, nil
}

// Ensure creates a missing config with defaults and returns its path.
func Ensure(root string) (string, error) {
	path := filepath.Join(root, "config.toml")
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		err = privatefile.Write(path, []byte(defaults))
	}
	return path, err
}
