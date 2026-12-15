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

func tryLock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == syscall.EWOULDBLOCK {
		return false, nil
	}
	return err == nil, err
}

var detached = &syscall.SysProcAttr{Setsid: true}
