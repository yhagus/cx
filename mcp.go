package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type mcpConfig struct{ args, env []string }
type mcpServer struct {
	Type, Command, Cwd, URL string
	Args                    []string
	Env, Headers            map[string]string
	Disabled                bool
	Enabled                 *bool
}

var serverName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
var mcpVariable = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z_0-9]*)(?::-([^}]*))?\}`)

func readMCP(path string) (map[string]mcpServer, string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, "", err
	}
	if !info.Mode().IsRegular() {
		return nil, "", fmt.Errorf("expected regular MCP file at %q", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, "", err
	}
	var doc struct {
		Servers map[string]mcpServer `json:"mcpServers"`
	}
	if len(data) > limit || json.Unmarshal(data, &doc) != nil || doc.Servers == nil {
		return nil, "", fmt.Errorf("invalid or oversized .mcp.json at %q", path)
	}
	for name := range doc.Servers {
		if !serverName.MatchString(name) {
			return nil, "", fmt.Errorf("invalid MCP server name in %q", path)
		}
	}
	return doc.Servers, fmt.Sprintf("%x", sha256.Sum256(append([]byte(path+"\x00"), data...))), nil
}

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
	s.mcp = mcpConfig{}
	seen := map[string]bool{}
	for dir := s.project; ; dir = filepath.Dir(dir) {
		path := filepath.Join(dir, ".mcp.json")
		if err := s.mergeMCP(path, seen, approve); err != nil {
			return err
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); !errors.Is(err, os.ErrNotExist) || filepath.Dir(dir) == dir {
			return nil
		}
	}
}

func (s *state) mergeMCP(path string, seen map[string]bool, approve func(string, []string) bool) error {
	servers, key, err := readMCP(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || len(servers) == 0 {
		return err
	}
	names := slices.Sorted(maps.Keys(servers))
	marker := filepath.Join(s.root, "mcp-trust", key)
	if _, err := os.Stat(marker); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if !approve(path, names) {
			return nil
		}
		if err := write(marker, nil); err != nil {
			return err
		}
	}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		spec := servers[name]
		if spec.Disabled || spec.Enabled != nil && !*spec.Enabled {
			continue
		}
		if err := s.mcp.add(path, key, name, spec); err != nil {
			return fmt.Errorf("MCP %s: %w", name, err)
		}
	}
	return nil
}

func expandMCP(value string) (string, error) {
	var err error
	result := mcpVariable.ReplaceAllStringFunc(value, func(match string) string {
		parts := mcpVariable.FindStringSubmatch(match)
		if v, ok := os.LookupEnv(parts[1]); ok {
			return v
		}
		if !strings.Contains(match, ":-") {
			err = fmt.Errorf("missing environment variable %s", parts[1])
		}
		return parts[2]
	})
	return result, err
}

func (m *mcpConfig) add(path, key, name string, spec mcpServer) error {
	var config string
	switch {
	case spec.Command != "" && (spec.Type == "" || spec.Type == "stdio"):
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		// Keep credentials and user-provided arguments out of the Codex command line.
		refs := map[string]bool{}
		values := append(slices.Clone(spec.Args), spec.Command, spec.Cwd)
		for _, v := range slices.AppendSeq(values, maps.Values(spec.Env)) {
			for _, part := range mcpVariable.FindAllStringSubmatch(v, -1) {
				refs[part[1]] = true
			}
		}
		vars, err := json.Marshal(append([]string{}, slices.Sorted(maps.Keys(refs))...))
		if err != nil {
			return err
		}
		config = fmt.Sprintf(`command=%q,args=["_mcp",%q,%q,%q],cwd=%q,env_vars=%s`, exe, path, key, name, filepath.Dir(path), vars)
	case spec.URL != "" && (spec.Type == "" || spec.Type == "http" || spec.Type == "streamable-http"):
		u, err := url.Parse(spec.URL)
		if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Contains(spec.URL, "${") || u.Scheme != "https" && u.Scheme != "http" {
			return errors.New("expected static HTTP URL without credentials or query")
		}
		var headers []string
		for _, header := range slices.Sorted(maps.Keys(spec.Headers)) {
			value, err := expandMCP(spec.Headers[header])
			if err != nil {
				return err
			}
			ref := "CX_MCP_HEADER_" + strconv.Itoa(len(m.env))
			m.env = append(m.env, ref+"="+value)
			headers = append(headers, fmt.Sprintf("%q=%q", header, ref))
		}
		config = fmt.Sprintf("url=%q,env_http_headers={%s}", spec.URL, strings.Join(headers, ","))
	default:
		return errors.New("expected stdio or streamable HTTP")
	}
	m.args = append(m.args, "-c", "mcp_servers."+name+"={"+config+"}")
	return nil
}

func runMCP(path, key, name string) error {
	servers, current, err := readMCP(path)
	if err != nil {
		return err
	}
	root, err := base()
	if err != nil {
		return err
	}
	if current != key || servers[name].Command == "" {
		return errors.New("MCP configuration changed, restart cx")
	}
	if _, err := os.Stat(filepath.Join(root, "mcp-trust", current)); err != nil {
		return err
	}
	spec := servers[name]
	command, err := expandMCP(spec.Command)
	if err != nil {
		return err
	}
	for i, arg := range spec.Args {
		spec.Args[i], err = expandMCP(arg)
		if err != nil {
			return err
		}
	}
	cmd := exec.Command(command, spec.Args...)
	cmd.Dir, err = expandMCP(spec.Cwd)
	if err != nil {
		return err
	}
	cmd.Env = cmd.Environ()
	for k, v := range spec.Env {
		value, err := expandMCP(v)
		if err != nil {
			return err
		}
		cmd.Env = append(cmd.Env, k+"="+value)
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	return cmd.Run()
}
