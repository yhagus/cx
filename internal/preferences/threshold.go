package preferences

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/yhagus/cx/internal/privatefile"
)

func validateThreshold(n int) error {
	if n < 0 || n > 80 {
		return errors.New("fallback.threshold_percent must be between 0 and 80")
	}
	return nil
}

func SetThreshold(root string, n int) error {
	if err := validateThreshold(n); err != nil {
		return err
	}
	path := filepath.Join(root, "config.toml")
	if info, err := os.Lstat(path); err == nil && info.Mode()&os.ModeSymlink != 0 {
		path, err = filepath.EvalSymlinks(path)
		if err != nil {
			return err
		}
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		data = []byte(defaults)
	} else if err != nil {
		return err
	}
	updated, err := editThreshold(string(data), n)
	if err != nil {
		return err
	}
	return privatefile.Write(path, []byte(updated))
}

var thresholdValue = regexp.MustCompile(`(?i)\bthreshold_percent["']?[ \t]*=[ \t]*([+-]?[0-9a-f_oxb]+)\b`)
var fallbackHeader = regexp.MustCompile(`(?im)^[ \t]*\[[ \t]*["']?fallback["']?[ \t]*\][ \t]*(?:#[^\r\n]*)?\r?$`)

// Keep comments, formatting and unknown settings. Only accept an edit if
// decoding it changes the actual fallback key, even inside multiline TOML.
func editThreshold(input string, n int) (string, error) {
	var before Config
	before.Fallback.Threshold = -1
	if _, err := toml.Decode(input, &before); err != nil {
		return "", err
	}
	if before.Fallback.Threshold == n {
		return input, nil
	}
	newline := "\n"
	if strings.Contains(input, "\r\n") {
		newline = "\r\n"
	}
	value := strconv.Itoa(n)
	valid := func(candidate string) bool {
		var got Config
		got.Fallback.Threshold = -1
		_, err := toml.Decode(candidate, &got)
		return err == nil && got.Fallback.Threshold == n
	}
	for _, m := range thresholdValue.FindAllStringSubmatchIndex(input, -1) {
		candidate := input[:m[2]] + value + input[m[3]:]
		if valid(candidate) {
			return candidate, nil
		}
	}
	line := "threshold_percent = " + value
	for _, m := range fallbackHeader.FindAllStringIndex(input, -1) {
		end := m[1]
		if end > 0 && input[end-1] == '\r' {
			end--
		}
		candidate := input[:end] + newline + line + input[end:]
		if valid(candidate) {
			return candidate, nil
		}
	}
	if input != "" {
		if !strings.HasSuffix(input, "\n") {
			input += newline
		}
		input += newline
	}
	candidate := input + "[fallback]" + newline + line + newline
	if valid(candidate) {
		return candidate, nil
	}
	return "", errors.New("could not safely edit fallback.threshold_percent in config.toml")
}
