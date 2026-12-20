package cli

import (
	"bufio"
	"fmt"
	"os"
	"strings"

	"github.com/yhagus/cx/internal/mcp"
)

func approveMCP(path string, names []string) bool {
	if !terminal(os.Stdin) {
		fmt.Fprintf(os.Stderr, "cx: skipping unapproved %q\n", path)
		return false
	}
	fmt.Fprintf(os.Stderr, "cx: %q can run commands or contact servers (%s). Reviewed and trust this file? [y/N] ", path, strings.Join(names, ", "))
	in := bufio.NewScanner(os.Stdin)
	return in.Scan() && strings.EqualFold(strings.TrimSpace(in.Text()), "y")
}

func (s *state) loadMCP(approve func(string, []string) bool) error {
	config, err := mcp.Load(s.root, s.project, approve)
	s.mcp = config
	return err
}
