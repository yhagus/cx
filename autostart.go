package main

import (
	"errors"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

func loginPath() (string, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(filepath.Dir(config), "LaunchAgents", "com.github.yhagus.cx.plist"), nil
	case "windows":
		return filepath.Join(config, "Microsoft", "Windows", "Start Menu", "Programs", "Startup", "yhagus-cx.cmd"), nil
	default:
		return filepath.Join(config, "autostart", "yhagus-cx.desktop"), nil
	}
}

func loginEntry(platform, exe string) ([]byte, error) {
	if strings.ContainsAny(exe, "\r\n") {
		return nil, errors.New("invalid cx executable path for login")
	}
	switch platform {
	case "darwin":
		return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
  <key>Label</key><string>com.github.yhagus.cx</string>
  <key>ProgramArguments</key>
  <array><string>%s</string><string>daemon</string><string>serve</string></array>
  <key>RunAtLoad</key><true/>
</dict>
</plist>
`, html.EscapeString(exe))), nil
	case "windows":
		return []byte("@echo off\r\nsetlocal DisableDelayedExpansion\r\n\"" + strings.ReplaceAll(exe, "%", "%%") + "\" daemon login\r\n"), nil
	default:
		// Desktop files unescape backslashes before parsing quoted Exec arguments.
		quoted := strings.NewReplacer("\\", "\\\\\\\\", "\"", "\\\\\"", "$", "\\\\$", "`", "\\\\`", "%", "%%").Replace(exe)
		return []byte("[Desktop Entry]\nType=Application\nName=cx\nTerminal=false\nExec=\"" + quoted + "\" daemon serve\n"), nil
	}
}

func removeIfPresent(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
