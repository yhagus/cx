//go:build !windows

package platform

import (
	"os"
	"syscall"
)

// Lock waits for an exclusive file lock.
func Lock(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX)
}

// Launch runs Codex with the supplied arguments and environment.
func Launch(path string, args, env []string) error {
	return syscall.Exec(path, append([]string{"codex"}, args...), env)
}

// TryLock attempts an exclusive file lock without waiting.
func TryLock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if err == syscall.EWOULDBLOCK {
		return false, nil
	}
	return err == nil, err
}

// Detached returns process attributes for the background daemon.
func Detached() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
