package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/BurntSushi/toml"
	"github.com/yhagus/cx/internal/privatefile"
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
	if text != desktop || got["hooks"] == nil || got["mcp_servers"] == nil {
		t.Fatal("profile did not receive the complete desktop config")
	}
	info, _ := os.Stat(path)
	shareAndRead(t, s, path)
	if again, _ := os.Stat(path); !again.ModTime().Equal(info.ModTime()) {
		t.Error("rewrote an up-to-date profile")
	}
	next := "[agents.reviewer]\nconfig_file = 'agents/reviewer.toml'\n"
	if err := privatefile.Write(filepath.Join(s.profile(primary), "config.toml"), []byte(next)); err != nil {
		t.Fatal(err)
	}
	if _, text := shareAndRead(t, s, path); text != next {
		t.Fatal("removed settings persisted")
	}
	if backup, err := os.ReadFile(path + ".before-cx"); err != nil || string(backup) != profile {
		t.Fatal("original profile config not preserved")
	}
}

func TestShareSettingsNewConfig(t *testing.T) {
	desktop := "model_reasoning_effort = 'high'\n[projects.'/a']\ntrust_level = 'trusted'\n"
	s, path := withProfiles(t, desktop, "")
	auth := filepath.Join(s.profile("work"), "auth.json")
	if err := privatefile.Write(auth, []byte("work")); err != nil {
		t.Fatal(err)
	}
	if err := privatefile.Write(filepath.Join(s.profile(primary), "auth.json"), []byte("desktop")); err != nil {
		t.Fatal(err)
	}
	if _, text := shareAndRead(t, s, path); text != desktop {
		t.Fatal("missing desktop settings")
	}
	if data, err := os.ReadFile(auth); err != nil || string(data) != "work" {
		t.Fatal("changed profile login")
	}
	if _, err := os.Stat(path + ".before-cx"); !os.IsNotExist(err) {
		t.Fatal("unexpected backup")
	}
}

func TestShareSettingsExistingProfile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks may require extra privileges")
	}
	s, path := withProfiles(t, "", "")
	if err := privatefile.Write(filepath.Join(s.profile("work"), "agents", "local.toml"), []byte("local")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"agents/reviewer.toml", "skills/example/SKILL.md", "rules/default.rules", "hooks.json"} {
		if err := privatefile.Write(filepath.Join(s.profile(primary), name), []byte("shared")); err != nil {
			t.Fatal(err)
		}
	}
	for range 2 {
		shareAndRead(t, s, path)
	}
	for _, name := range []string{"agents/reviewer.toml", "skills/example/SKILL.md", "rules/default.rules", "hooks.json"} {
		if data, err := os.ReadFile(filepath.Join(s.profile("work"), name)); err != nil || string(data) != "shared" {
			t.Errorf("missing %s", name)
		}
	}
}

func TestInvalidDesktopConfigPreservesProfile(t *testing.T) {
	s, path := withProfiles(t, "invalid = [", "model = 'work'")
	if err := s.shareSettings("work"); err == nil {
		t.Fatal("accepted invalid config")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "model = 'work'" {
		t.Fatal("lost profile config")
	}
}

func TestShareSettingsKeepsProfileHookTrust(t *testing.T) {
	desktop := "model = 'new'\n[hooks.state.'desktop']\ntrusted_hash = 'shared'\n"
	s, path := withProfiles(t, desktop, "")
	shareAndRead(t, s, path)
	key := filepath.Join(s.profile("work"), "hooks.json") + ":pre_tool_use:0:0"
	approved := "model = 'old'\n[" + toml.Key{"hooks", "state", key}.String() + "]\ntrusted_hash = 'approved'\ntrusted_content_hash = 'content'\n"
	if err := privatefile.Write(path, []byte(approved)); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, raw := shareAndRead(t, s, path)
		states := got["hooks"].(map[string]any)["state"].(map[string]any)
		local, _ := states[key].(map[string]any)
		if local["trusted_hash"] != "approved" || local["trusted_content_hash"] != "content" {
			t.Fatalf("lost profile hook approval:\n%s", raw)
		}
		if got["model"] != "new" || states["desktop"] == nil {
			t.Fatalf("lost desktop settings:\n%s", raw)
		}
	}
	if data, err := os.ReadFile(filepath.Join(s.profile(primary), "config.toml")); err != nil || string(data) != desktop {
		t.Fatal("changed desktop config")
	}
}

func TestLaunchKeepsProfileReasoningEffort(t *testing.T) {
	desktop := "model = 'a'\nmodel_reasoning_effort = 'medium'\n[tui]\ncolor = true\n"
	s, path := withProfiles(t, desktop, "")
	shareAndRead(t, s, path)
	if err := privatefile.Write(path, []byte("model = 'a'\nmodel_reasoning_effort = 'xhigh'\n")); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, _ := shareAndRead(t, s, path)
		if got["model_reasoning_effort"] != "xhigh" || got["tui"] == nil {
			t.Fatalf("launch lost profile effort or shared settings: %v", got)
		}
	}
}

func TestInheritedEffortFollowsDesktop(t *testing.T) {
	s, path := withProfiles(t, "model_reasoning_effort = 'medium'", "")
	shareAndRead(t, s, path)
	if err := privatefile.Write(filepath.Join(s.profile(primary), "config.toml"), []byte("model_reasoning_effort = 'high'")); err != nil {
		t.Fatal(err)
	}
	got, _ := shareAndRead(t, s, path)
	if got["model_reasoning_effort"] != "high" {
		t.Fatal(got)
	}
}

func TestSharedPreferencesAcrossProfiles(t *testing.T) {
	desktop := "model = 'a'\nmodel_reasoning_effort = 'medium'\n"
	s, path := withProfiles(t, desktop, "")
	if err := privatefile.Write(filepath.Join(s.profile(primary), "hooks.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	shareAndRead(t, s, path)
	if err := edit("add", "spare"); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	key := func(name string) string { return filepath.Join(s.profile(name), "hooks.json") + ":pre_tool_use:0:0" }
	write := func(path, body string) {
		t.Helper()
		if err := privatefile.Write(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "model = 'a'\nmodel_reasoning_effort = 'high'\n["+toml.Key{"hooks", "state", key("work")}.String()+"]\ntrusted_hash = 'approved'\ntrusted_content_hash = 'content'\n")
	spare := filepath.Join(s.profile("spare"), "config.toml")
	for range 2 {
		if err := s.shareSettings("spare"); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Effort string `toml:"model_reasoning_effort"`
			Hooks  struct{ State map[string]map[string]any }
		}
		if _, err := toml.DecodeFile(spare, &got); err != nil {
			t.Fatal(err)
		}
		if got.Effort != "high" {
			t.Errorf("fresh launch effort %q", got.Effort)
		}
		if runtime.GOOS != "windows" {
			approval := got.Hooks.State[key("spare")]
			if approval["trusted_hash"] != "approved" || approval["trusted_content_hash"] != "content" {
				t.Error("lost shared approval")
			}
		}
	}
	write(spare, desktop)
	if got, _ := shareAndRead(t, s, path); got["model_reasoning_effort"] != "medium" {
		t.Fatal("could not return to desktop effort")
	}
}

func TestSharedHookRequiresSameFileAndRespectsLocalDecision(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks may require extra privileges")
	}
	for _, test := range []string{"linked", "different", "disabled"} {
		t.Run(test, func(t *testing.T) {
			s, path := withProfiles(t, "", "")
			src := filepath.Join(s.profile(primary), "hooks.json")
			dst := filepath.Join(s.profile("work"), "hooks.json")
			entry := func(file string) string {
				return "[" + toml.Key{"hooks", "state", file + ":pre_tool_use:0:0"}.String() + "]\n"
			}
			files := map[string]string{src: "{}", filepath.Join(s.profile(primary), "config.toml"): entry(src) + "trusted_hash = 'approved'\n"}
			if test == "different" {
				files[dst] = "{}"
			}
			if test == "disabled" {
				files[path] = entry(dst) + "enabled = false\n"
			}
			for file, body := range files {
				if err := privatefile.Write(file, []byte(body)); err != nil {
					t.Fatal(err)
				}
			}
			got, _ := shareAndRead(t, s, path)
			states := got["hooks"].(map[string]any)["state"].(map[string]any)
			local, _ := states[dst+":pre_tool_use:0:0"].(map[string]any)
			if (local["trusted_hash"] == "approved") != (test == "linked") {
				t.Fatal(local)
			}
			if test == "disabled" && local["enabled"] != false {
				t.Fatal(local)
			}
		})
	}
}

func TestDesktopLaunchUsesSharedEffortWithoutRewritingDesktop(t *testing.T) {
	const desktop = "model = 'a'\nmodel_reasoning_effort = 'medium'\n"
	s, path := withProfiles(t, desktop, "model = 'a'\nmodel_reasoning_effort = 'high'\n")
	if err := s.shareSettings(primary); err != nil {
		t.Fatal(err)
	}
	if args := s.chatArgs(primary); len(args) != 2 || args[1] != `model_reasoning_effort="high"` {
		t.Fatal(args)
	}
	file := filepath.Join(s.profile(primary), "config.toml")
	if data, err := os.ReadFile(file); err != nil || string(data) != desktop {
		t.Fatal("desktop changed")
	}
	if err := privatefile.Write(file, []byte("model = 'b'\nmodel_reasoning_effort = 'low'\n")); err != nil {
		t.Fatal(err)
	}
	if got, _ := shareAndRead(t, s, path); got["model_reasoning_effort"] != "low" {
		t.Fatal("carried an override across models")
	}
}

func TestSharedServiceTier(t *testing.T) {
	const desktop = "model = 'a'\nservice_tier = 'priority'\nmodel_reasoning_effort = 'medium'\n"
	s, path := withProfiles(t, desktop, "model = 'a'\nservice_tier = 'default'\n")
	if got, _ := shareAndRead(t, s, path); got["service_tier"] != "priority" {
		t.Fatal("stale profile overrode desktop on first sync")
	}
	if err := privatefile.Write(path, []byte("model = 'a'\nservice_tier = 'default'\nmodel_reasoning_effort = 'high'\n")); err != nil {
		t.Fatal(err)
	}
	if err := s.shareSettings(primary); err != nil {
		t.Fatal(err)
	}
	if args := s.chatArgs(primary); len(args) != 4 || args[1] != `model_reasoning_effort="high"` || args[3] != `service_tier="default"` {
		t.Errorf("desktop args = %q", args)
	}
	if data, err := os.ReadFile(filepath.Join(s.profile(primary), "config.toml")); err != nil || string(data) != desktop {
		t.Fatal("changed desktop config")
	}
	if err := edit("add", "spare"); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	spare := filepath.Join(s.profile("spare"), "config.toml")
	if err := s.shareSettings("spare"); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if _, err := toml.DecodeFile(spare, &got); err != nil || got["service_tier"] != "default" {
		t.Fatalf("spare config = %v, err = %v", got, err)
	}
	if err := privatefile.Write(spare, []byte("model = 'a'\nservice_tier = 'priority'\n")); err != nil {
		t.Fatal(err)
	}
	if got, _ := shareAndRead(t, s, path); got["service_tier"] != "priority" || got["model_reasoning_effort"] != "high" {
		t.Fatalf("return to Fast mode = %v", got)
	}
}
