package cli

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/cx/internal/privatefile"
)

func TestProjectMCP(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "repo", "sub")
	s := state{root: filepath.Join(root, "home"), project: sub}
	put := func(path, data string) {
		t.Helper()
		if err := privatefile.Write(path, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	put(filepath.Join(root, ".mcp.json"), "invalid")
	put(filepath.Join(root, "repo", ".git"), "gitdir: worktree")
	path := filepath.Join(root, "repo", ".mcp.json")
	put(path, `{"mcpServers":{"sample":{"command":"demo","args":["private"],"env":{"TOKEN":"private"}},"remote":{"url":"https://example.org"}}}`)
	put(filepath.Join(sub, ".mcp.json"), `{"mcpServers":{"remote":{"url":"https://local.example","headers":{"Authorization":"${TEST_TOKEN}"}}}}`)
	t.Setenv("TEST_TOKEN", "private")
	deny := func(string, []string) bool { return false }
	if err := s.loadMCP(deny); err != nil || len(s.mcp.Args) != 0 {
		t.Fatalf("unapproved config: %v", err)
	}
	if err := s.loadMCP(func(string, []string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"default", "standby"} {
		cmd := s.chatServer(t.Context(), profile)
		args := strings.Join(cmd.Args, " ")
		if !strings.Contains(args, "mcp_servers.sample=") || !strings.Contains(args, "https://local.example") || strings.Contains(args, "\"private\"") || strings.Contains(args, "example.org") || !strings.Contains(strings.Join(cmd.Env, "\n"), "=private") {
			t.Errorf("wrong config for %s: %s", profile, args)
		}
	}
	put(path, `{"mcpServers":{"sample":{"command":"changed"}}}`)
	if err := s.loadMCP(deny); err != nil || len(s.mcp.Args) != 2 || !strings.Contains(s.mcp.Args[1], "remote") {
		t.Fatalf("changed config still trusted or unchanged config lost: %v", err)
	}
}
