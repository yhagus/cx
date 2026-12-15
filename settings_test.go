package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// withProfiles registers a "work" profile, writes desktop as the desktop
// config.toml and profile (when not empty) as work's, and returns the state
// and work's config path.
func withProfiles(t *testing.T, desktop, profile string) (*state, string) {
	t.Helper()
	setHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	if err := edit("add", "work"); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.profile(primary), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.profile(primary), "config.toml"), []byte(desktop), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.profile("work"), "config.toml")
	if profile != "" {
		if err := os.WriteFile(path, []byte(profile), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return s, path
}

// shareAndRead runs shareSettings for work and returns its decoded config and
// raw text.
func shareAndRead(t *testing.T, s *state, path string) (map[string]any, string) {
	t.Helper()
	if err := s.shareSettings("work"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if _, err := toml.Decode(string(data), &got); err != nil {
		t.Fatalf("invalid result %v:\n%s", err, data)
	}
	return got, string(data)
}

func TestShareSettings(t *testing.T) {
	desktop := `model = "a"
approval_policy = "on-request"
model_context_window = 200000

[mcp_servers.y]
command = "y"
env = { TOKEN = "secret" }

[hooks.state]
hash = "h"

[tui]
screen_reader_detection_done = true
status_line = ["model-with-reasoning", "context-used"]
status_line_use_colors = true

[tui.model_availability_nux]
"m" = 4
`
	profile := `# my comment
model = "b"
model_verbosity = "low"

[tui]
screen_reader_detection_done = false
status_line = [
  "model",
]

[mcp_servers.x]
command = "x"
`
	s, path := withProfiles(t, desktop, profile)
	got, text := shareAndRead(t, s, path)

	if got["model"] != "a" || got["approval_policy"] != "on-request" || got["model_context_window"] != int64(200000) {
		t.Errorf("root keys not copied:\n%s", text)
	}
	if got["model_verbosity"] != "low" {
		t.Errorf("model_verbosity = %v, want %q kept:\n%s", got["model_verbosity"], "low", text)
	}
	if first := strings.Index(text, "["); strings.Index(text, `model = "a"`) > first || strings.Index(text, "approval_policy") > first {
		t.Errorf("root keys placed after a table:\n%s", text)
	}
	mcp, _ := got["mcp_servers"].(map[string]any)
	if !strings.Contains(text, "# my comment") || mcp["x"] == nil {
		t.Errorf("lost profile settings:\n%s", text)
	}
	if mcp["y"] != nil || got["hooks"] != nil {
		t.Errorf("copied per-profile tables:\n%s", text)
	}
	tui := got["tui"].(map[string]any)
	if tui["status_line_use_colors"] != true || len(tui["status_line"].([]any)) != 2 || tui["screen_reader_detection_done"] != false || tui["model_availability_nux"] != nil {
		t.Errorf("unexpected tui %+v:\n%s", tui, text)
	}

	info, _ := os.Stat(path)
	if _, again := shareAndRead(t, s, path); again != text {
		t.Errorf("second run changed the file:\n%s", again)
	}
	if again, _ := os.Stat(path); !again.ModTime().Equal(info.ModTime()) {
		t.Error("rewrote an up-to-date profile")
	}
}

func TestShareSettingsNewConfig(t *testing.T) {
	desktop := `approval_policy = "never"
approvals_reviewer = "auto"

[tui]
status_line = ["model"]
`
	s, path := withProfiles(t, desktop, "")
	got, text := shareAndRead(t, s, path)
	if got["approval_policy"] != "never" || got["approvals_reviewer"] != "auto" {
		t.Errorf("approval settings not copied:\n%s", text)
	}
	if !strings.HasPrefix(text, "approval_policy = ") || !strings.Contains(text, "\n[tui]\nstatus_line = ") {
		t.Errorf("unexpected new config:\n%s", text)
	}
}

func TestShareSettingsProjectTrust(t *testing.T) {
	desktop := `[projects."/Users/x/my proj"]
trust_level = "trusted"

[projects."/a"]
trust_level = "trusted"
`
	profile := `[projects."/a"] # added by codex
trust_level = "untrusted"
`
	s, path := withProfiles(t, desktop, profile)
	got, text := shareAndRead(t, s, path)
	projects := got["projects"].(map[string]any)
	for _, p := range []string{"/Users/x/my proj", "/a"} {
		if trust := projects[p].(map[string]any)["trust_level"]; trust != "trusted" {
			t.Errorf("%s trust_level = %v, want %q:\n%s", p, trust, "trusted", text)
		}
	}
	if n := strings.Count(text, `[projects."/a"]`); n != 1 {
		t.Errorf("project table appears %d times, want 1:\n%s", n, text)
	}
}
