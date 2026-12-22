package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	if len(os.Args) == 3 && os.Args[1] == "--remote" && strings.HasPrefix(os.Args[2], "unix://") {
		fmt.Println(os.Getenv("CODEX_HOME"))
		return
	}
	if len(os.Args) != 2 || os.Args[1] != "login" {
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(os.Getenv("CODEX_HOME"), "login-called"), nil, 0600); err != nil {
		panic(err)
	}
}
