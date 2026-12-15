package main

import (
	"os"
	"path/filepath"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] != "login" {
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "login-called"), nil, 0600); err != nil {
		panic(err)
	}
}
