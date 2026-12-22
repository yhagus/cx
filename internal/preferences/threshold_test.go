package preferences

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yhagus/cx/internal/privatefile"
)

func TestThresholdEditPreservesTOML(t *testing.T) {
	for _, tc := range []struct{ name, before, want string }{
		{"new section", "[dashboard]\nshow_email = true", "[dashboard]\nshow_email = true\n\n[fallback]\nthreshold_percent = 12\n"},
		{"old config", "[fallback] # hello\r\nenabled = false\r\n", "[fallback] # hello\r\nthreshold_percent = 12\r\nenabled = false\r\n"},
		{"existing", "[fallback]\n  threshold_percent=81  # reserve\n", "[fallback]\n  threshold_percent=12  # reserve\n"},
		{"dotted", "fallback.threshold_percent = 4\n", "fallback.threshold_percent = 12\n"},
		{"invalid", "[fallback", "[fallback"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "config.toml")
			if err := privatefile.Write(path, []byte(tc.before)); err != nil {
				t.Fatal(err)
			}
			err := SetThreshold(root, 12)
			if (err != nil) != (tc.name == "invalid") {
				t.Fatalf("unexpected result %v", err)
			}
			if data, err := os.ReadFile(path); err != nil || string(data) != tc.want {
				t.Fatalf("got %q, want %q", data, tc.want)
			}
		})
	}
}

func TestThresholdIgnoresLookalikes(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config.toml")
	prefix := "[warmup]\nprompt = '''\n[fallback]\nthreshold_percent = 10\n'''\n[other]\nthreshold_percent = 10\n"
	if err := privatefile.Write(path, []byte(prefix+"[fallback]\nthreshold_percent = 10\n")); err != nil {
		t.Fatal(err)
	}
	if err := SetThreshold(root, 15); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.HasPrefix(string(data), prefix) {
		t.Fatal("changed prompt or another section")
	}
}

func TestFallbackThresholdConfig(t *testing.T) {
	root := t.TempDir()
	s, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if s.Fallback.Threshold != 0 {
		t.Fatal("threshold must default to zero")
	}
	for _, n := range []int{-1, 0, 10, 80, 81} {
		if err := privatefile.Write(filepath.Join(root, "config.toml"), []byte(fmt.Sprintf("[fallback]\nthreshold_percent = %d\n", n))); err != nil {
			t.Fatal(err)
		}
		got, err := Load(root)
		if n < 0 || n > 80 {
			if err == nil {
				t.Errorf("accepted %d", n)
			}
		} else if err != nil || got.Fallback.Threshold != n {
			t.Errorf("threshold %d: %v", n, err)
		}
	}
}

func TestThresholdCreatesDefaultConfig(t *testing.T) {
	root := t.TempDir()
	if err := SetThreshold(root, 0); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(root, "config.toml")); err != nil || string(got) != defaults {
		t.Fatal("missing default configuration", err)
	}
}
