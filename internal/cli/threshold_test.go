package cli

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestThresholdCommand(t *testing.T) {
	home := t.TempDir()
	setHome(t, home)
	path := filepath.Join(home, ".cx", "config.toml")
	if err := Run([]string{"fallback", "threshold"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("reading the default created a config")
	}
	if err := Run([]string{"config"}); err != nil {
		t.Fatal(err)
	}
	defaults, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"80", "10", "0"} {
		if err := Run([]string{"fallback", "threshold", value}); err != nil {
			t.Fatal(err)
		}
		s, err := load()
		if err != nil {
			t.Fatal(err)
		}
		if got := s.prefs.Fallback.Threshold; strconv.Itoa(got) != value {
			t.Fatalf("saved %d, want %s", got, value)
		}
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(defaults) {
		t.Fatal("unexpected changes to default config")
	}
	for _, args := range [][]string{{"fallback"}, {"fallback", "threshold", "-1"}, {"fallback", "threshold", "81"}, {"fallback", "threshold", "1.5"}, {"fallback", "threshold", "5", "10"}} {
		if err := Run(args); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
	if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
		t.Fatal("invalid command changed config")
	}
}
