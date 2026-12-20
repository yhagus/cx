package cli

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"github.com/yhagus/cx/internal/privatefile"
)

var sensitive = regexp.MustCompile("(?i)(bearer +|sk-[a-z0-9_-]{10,}|-----BEGIN .*PRIVATE KEY|(?:token|password|secret|api[_-]?key|authorization)[ \\t]*[:=])")

func (s *state) notePath(task string) string {
	return filepath.Join(s.root, "checkpoints", fmt.Sprintf("%x", sha256.Sum256([]byte(s.project))), task+".txt")
}

func (s *state) saveNote(task, note string) error {
	if !valid.MatchString(task) || strings.TrimSpace(note) == "" || len(note) > 16384 || sensitive.MatchString(note) || strings.IndexFunc(note, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) >= 0 {
		return errors.New("invalid task name, empty, oversized or potentially sensitive note")
	}
	return privatefile.Write(s.notePath(task), []byte(note))
}
