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
	bareKey     = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
)

// sharedRootKeys are the top-level preferences every profile takes from the
// desktop config: model, reasoning, approval and sandbox choices. Everything
// else at the root, such as model_providers, may hold secrets or per-home
// state, so it stays with each profile.
var sharedRootKeys = []string{
	"model",
	"model_reasoning_effort",
	"model_reasoning_summary",
	"model_verbosity",
	"plan_mode_reasoning_effort",
	"model_context_window",
	"model_auto_compact_token_limit",
	"approval_policy",
	"approvals_reviewer",
	"sandbox_mode",
	"personality",
}

// sharedTables are the desktop tables whose plain keys every profile takes.
var sharedTables = []string{"tui", "sandbox_workspace_write"}

// section is one part of a config.toml that cx keeps in sync: the table
// named by header (nil for the root, the lines before the first table) and
// the keys to set in it.
type section struct {
	header []string
	keys   map[string]any
}

// sharedSettings returns the desktop profile's shared preferences, in a fixed
// order. Nested tables, *_done and *_nux keys record what Codex has already
// shown a profile, so they stay with each profile. Project tables carry only
// trust_level.
func sharedSettings(config string) ([]section, error) {
	var doc map[string]any
	if _, err := toml.DecodeFile(config, &doc); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	root := map[string]any{}
	for _, k := range sharedRootKeys {
		if v, ok := doc[k]; ok {
			root[k] = v
		}
	}
	sections := []section{{keys: root}}
	for _, name := range sharedTables {
		table, _ := doc[name].(map[string]any)
		keys := map[string]any{}
		for k, v := range table {
			if _, nested := v.(map[string]any); !nested && !perProfileFlag(k) {
				keys[k] = v
			}
		}
		sections = append(sections, section{header: []string{name}, keys: keys})
	}
	projects, _ := doc["projects"].(map[string]any)
	paths := make([]string, 0, len(projects))
	for p := range projects {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		project, _ := projects[p].(map[string]any)
		if trust, ok := project["trust_level"]; ok {
			sections = append(sections, section{
				header: []string{"projects", p},
				keys:   map[string]any{"trust_level": trust},
			})
		}
	}
	return slices.DeleteFunc(sections, func(s section) bool { return len(s.keys) == 0 }), nil
}

// perProfileFlag reports whether a key records a notice or onboarding step
// Codex has already shown in this profile.
func perProfileFlag(key string) bool {
	return strings.HasSuffix(key, "_done") || strings.HasSuffix(key, "_nux")
}

func tomlLine(key string, value any) (string, error) {
	var b bytes.Buffer
	if err := toml.NewEncoder(&b).Encode(map[string]any{key: value}); err != nil {
		return "", err
	}
	return strings.TrimSpace(b.String()), nil
}

// quoteKey returns key as it appears in a table header, quoted the way the
// encoder quotes it in a key/value line when it is not a bare key.
func quoteKey(key string) (string, error) {
	if bareKey.MatchString(key) {
		return key, nil
	}
	line, err := tomlLine(key, "")
	if err != nil {
		return "", err
	}
	return strings.TrimSuffix(line, ` = ""`), nil
}

// headerLine returns the [a."b c"] line that opens the table named by header.
func headerLine(header []string) (string, error) {
	parts := make([]string, len(header))
	for i, k := range header {
		q, err := quoteKey(k)
		if err != nil {
			return "", err
		}
		parts[i] = q
	}
	return "[" + strings.Join(parts, ".") + "]", nil
}

// headerPattern matches the line that opens the table named by header,
// written bare, double- or single-quoted, with any spacing and a trailing
// comment.
func headerPattern(header []string) (*regexp.Regexp, error) {
	parts := make([]string, len(header))
	for i, k := range header {
		q, err := quoteKey(k)
		if err != nil {
			return nil, err
		}
		forms := []string{regexp.QuoteMeta(q), regexp.QuoteMeta(`'` + k + `'`)}
		if q == k {
			forms = append(forms, regexp.QuoteMeta(`"`+k+`"`))
		}
		parts[i] = "(?:" + strings.Join(forms, "|") + ")"
	}
	return regexp.Compile(`^\s*\[\s*` + strings.Join(parts, `\s*\.\s*`) + `\s*\]\s*(#.*)?$`)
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

// withSection rewrites only the lines of one section of a profile's
// config.toml so they carry the given keys, keeping comments and every other
// setting in place. Root keys go before the first table header, where TOML
// reads them as top-level keys; a missing table is appended to the file.
func withSection(text string, s section) (string, error) {
	names := make([]string, 0, len(s.keys))
	for k := range s.keys {
		names = append(names, k)
	}
	slices.Sort(names)
	set := make([]string, 0, len(names))
	for _, k := range names {
		line, err := tomlLine(k, s.keys[k])
		if err != nil {
			return "", err
		}
		set = append(set, line)
	}
	lines := strings.Split(text, "\n")
	start := -1
	if s.header != nil {
		pattern, err := headerPattern(s.header)
		if err != nil {
			return "", err
		}
		start = slices.IndexFunc(lines, pattern.MatchString)
		if start < 0 {
			header, err := headerLine(s.header)
			if err != nil {
				return "", err
			}
			trimmed := strings.TrimRight(text, "\n")
			if trimmed != "" {
				trimmed += "\n\n"
			}
			return trimmed + header + "\n" + strings.Join(set, "\n") + "\n", nil
		}
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if tableHeader.MatchString(lines[i]) {
			end = i
			break
		}
	}
	var body []string
	for i := start + 1; i < end; {
		key, _, ok := strings.Cut(lines[i], "=")
		key = strings.Trim(strings.TrimSpace(key), `"`)
		if _, shared := s.keys[key]; ok && shared {
			i = valueEnd(lines, i)
			continue
		}
		body = append(body, lines[i])
		i++
	}
	content := len(body)
	for content > 0 && strings.TrimSpace(body[content-1]) == "" {
		content--
	}
	tail := body[content:]
	if len(tail) == 0 && end < len(lines) {
		tail = []string{""}
	}
	out := slices.Concat(lines[:start+1], body[:content], set, tail, lines[end:])
	return strings.Join(out, "\n"), nil
}

// lookup returns the table named by header in a decoded config, or nil.
func lookup(doc map[string]any, header []string) map[string]any {
	table := doc
	for _, k := range header {
		table, _ = table[k].(map[string]any)
	}
	return table
}

// shareSettings copies the desktop profile's shared preferences into a
// secondary profile before Codex starts there, so model, approval, sandbox,
// project trust and display settings match whichever profile is selected.
// The desktop config.toml is the source of truth: cx overwrites those keys
// and leaves keys the desktop config lacks alone.
func (s *state) shareSettings(name string) error {
	if name == primary {
		return nil
	}
	sections, err := sharedSettings(filepath.Join(s.profile(primary), "config.toml"))
	if err != nil || len(sections) == 0 {
		return err
	}
	path := filepath.Join(s.profile(name), "config.toml")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var current map[string]any
	if _, err := toml.Decode(string(data), &current); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	text := string(data)
	changed := false
	for _, sec := range sections {
		table := lookup(current, sec.header)
		same := true
		for k, v := range sec.keys {
			if !reflect.DeepEqual(table[k], v) {
				same = false
			}
		}
		if same {
			continue
		}
		if text, err = withSection(text, sec); err != nil {
			return err
		}
		changed = true
	}
	if !changed {
		return nil
	}
	var check map[string]any
	if _, err := toml.Decode(text, &check); err != nil {
		return fmt.Errorf("could not merge shared settings into %s: %w", path, err)
	}
	return write(path, []byte(text))
}

func (s *state) shareSettingsOrWarn(name string) {
	if err := s.shareSettings(name); err != nil {
		fmt.Fprintln(os.Stderr, "cx: shared settings not copied:", err)
	}
}
