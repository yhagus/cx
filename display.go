package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"
)

var (
	tableHeader = regexp.MustCompile(`^\s*\[`)
	tuiHeader   = regexp.MustCompile(`^\s*\[tui\]\s*(#.*)?$`)
)

// displaySettings returns the desktop profile's [tui] preferences, such as
// status_line and its colors. Nested tables and *_done flags record what
// Codex has already shown a profile, so they stay with each profile.
func displaySettings(config string) (map[string]any, error) {
	var doc struct{ TUI map[string]any }
	if _, err := toml.DecodeFile(config, &doc); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	keys := map[string]any{}
	for k, v := range doc.TUI {
		if _, table := v.(map[string]any); !table && !strings.HasSuffix(k, "_done") {
			keys[k] = v
		}
	}
	return keys, nil
}

func tomlLine(key string, value any) (string, error) {
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(map[string]any{key: value}); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

// valueEnd returns the index after the last line of the key/value pair that
// starts at line i, following arrays and strings across lines.
func valueEnd(lines []string, i int) int {
	for j := i + 1; j <= len(lines); j++ {
		var probe map[string]any
		if _, err := toml.Decode(strings.Join(lines[i:j], "\n"), &probe); err == nil {
			return j
		}
	}
	return i + 1
}

// withDisplay rewrites only the [tui] lines of a profile's config.toml so they
// carry the given keys, keeping comments and every other setting in place.
func withDisplay(text string, keys map[string]any) (string, error) {
	names := make([]string, 0, len(keys))
	for k := range keys {
		names = append(names, k)
	}
	slices.Sort(names)
	set := make([]string, 0, len(names))
	for _, k := range names {
		line, err := tomlLine(k, keys[k])
		if err != nil {
			return "", err
		}
		set = append(set, line)
	}
	lines := strings.Split(text, "\n")
	start := slices.IndexFunc(lines, tuiHeader.MatchString)
	if start < 0 {
		trimmed := strings.TrimRight(text, "\n")
		if trimmed != "" {
			trimmed += "\n\n"
		}
		return trimmed + "[tui]\n" + strings.Join(set, "\n") + "\n", nil
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if tableHeader.MatchString(lines[i]) {
			end = i
			break
		}
	}
	var section []string
	for i := start + 1; i < end; {
		key, _, ok := strings.Cut(lines[i], "=")
		key = strings.Trim(strings.TrimSpace(key), `"`)
		if ok && keys[key] != nil {
			i = valueEnd(lines, i)
			continue
		}
		section = append(section, lines[i])
		i++
	}
	out := slices.Concat(lines[:start+1], set, section, lines[end:])
	return strings.Join(out, "\n"), nil
}

// shareDisplay copies the desktop profile's [tui] preferences into a secondary
// profile before Codex starts there, so the terminal looks the same whichever
// profile is selected. The desktop config.toml is the source of truth.
func (s *state) shareDisplay(name string) error {
	if name == primary {
		return nil
	}
	keys, err := displaySettings(filepath.Join(s.profile(primary), "config.toml"))
	if err != nil || len(keys) == 0 {
		return err
	}
	path := filepath.Join(s.profile(name), "config.toml")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var current struct{ TUI map[string]any }
	if _, err := toml.Decode(string(data), &current); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	same := true
	for k, v := range keys {
		if !reflect.DeepEqual(current.TUI[k], v) {
			same = false
		}
	}
	if same {
		return nil
	}
	text, err := withDisplay(string(data), keys)
	if err != nil {
		return err
	}
	var check struct{ TUI map[string]any }
	if _, err := toml.Decode(text, &check); err != nil {
		return fmt.Errorf("could not merge display settings into %s: %w", path, err)
	}
	return write(path, []byte(text))
}

func (s *state) shareDisplayOrWarn(name string) {
	if err := s.shareDisplay(name); err != nil {
		fmt.Fprintln(os.Stderr, "cx: display settings not copied:", err)
	}
}
