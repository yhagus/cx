//go:build !windows

package main

import (
	"os"
	"syscall"
)

func lock(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}

func launch(path string, args, env []string) error {
	return syscall.Exec(path, append([]string{"codex"}, args...), env)
}
