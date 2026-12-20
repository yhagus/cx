package mcp_test

import (
	"path/filepath"
	"testing"

	"github.com/yhagus/cx/internal/mcp"
	"github.com/yhagus/cx/internal/privatefile"
)

func TestDisabledServerShadowsParent(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "child")
	for path, data := range map[string]string{
		filepath.Join(root, ".git"):       "gitdir: worktree",
		filepath.Join(root, ".mcp.json"):  `{"mcpServers":{"docs":{"url":"https://example.org"}}}`,
		filepath.Join(child, ".mcp.json"): `{"mcpServers":{"docs":{"disabled":true}}}`,
	} {
		if err := privatefile.Write(path, []byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	config, err := mcp.Load(t.TempDir(), child, func(string, []string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if len(config.Args) != 0 {
		t.Fatalf("disabled server inherited from parent: %v", config.Args)
	}
}
