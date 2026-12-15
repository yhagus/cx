package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

func TestShareDisplay(t *testing.T) {
	setHome(t, t.TempDir())
	t.Chdir(t.TempDir())
	if err := edit("add", "work"); err != nil {
		t.Fatal(err)
	}
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	desktop := `model = "a"
[tui]
screen_reader_detection_done = true
status_line = ["model-with-reasoning", "context-used"]
status_line_use_colors = true

[tui.model_availability_nux]
"m" = 4
`
	if err := os.MkdirAll(s.profile(primary), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.profile(primary), "config.toml"), []byte(desktop), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.profile("work"), "config.toml")
	profile := `# my comment
model = "b"

[tui]
screen_reader_detection_done = false
status_line = [
  "model",
]

[mcp_servers.x]
command = "x"
`
	if err := os.WriteFile(path, []byte(profile), 0600); err != nil {
		t.Fatal(err)
	}
	if err := s.shareDisplay("work"); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	var got struct {
		Model string
		TUI   map[string]any
		MCP   map[string]any `toml:"mcp_servers"`
	}
	if _, err := toml.Decode(string(data), &got); err != nil {
		t.Fatalf("invalid result %v:\n%s", err, data)
	}
	if !strings.Contains(string(data), "# my comment") || got.Model != "b" || got.MCP["x"] == nil {
		t.Fatalf("lost profile settings:\n%s", data)
	}
	if got.TUI["status_line_use_colors"] != true || len(got.TUI["status_line"].([]any)) != 2 || got.TUI["screen_reader_detection_done"] != false || got.TUI["model_availability_nux"] != nil {
		t.Fatalf("unexpected tui %+v:\n%s", got.TUI, data)
	}
	info, _ := os.Stat(path)
	if err := s.shareDisplay("work"); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.Stat(path); !again.ModTime().Equal(info.ModTime()) {
		t.Error("rewrote an up-to-date profile")
	}

	empty := filepath.Join(s.profile("work"), "config.toml")
	if err := os.Remove(empty); err != nil {
		t.Fatal(err)
	}
	if err := s.shareDisplay("work"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(empty); !strings.HasPrefix(string(data), "[tui]\nstatus_line = ") {
		t.Fatalf("unexpected new config:\n%s", data)
	}
}
