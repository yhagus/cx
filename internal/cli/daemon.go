package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"github.com/yhagus/cx/internal/platform"
	"github.com/yhagus/cx/internal/privatefile"
)

// The worker holds this lock until all its Codex children have exited.
// A crash releases it automatically, without relying on a reusable PID.
func daemonLock(root string) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(root, "daemon.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	ok, err := platform.TryLock(f)
	if !ok {
		f.Close()
		return nil, err
	}
	return f, nil
}

func daemonRunning(root string) (bool, error) {
	f, err := daemonLock(root)
	if f != nil {
		f.Close()
	}
	return f == nil && err == nil, err
}

func daemon(args []string) error {
	if len(args) != 1 {
		return errors.New("use cx start, cx daemon status or cx quit")
	}
	action := args[0]
	switch action {
	case "start", "status", "stop", "serve", "login":
	default:
		return errors.New("use cx start, cx daemon status or cx quit")
	}
	root, err := base()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(root, 0700); err != nil {
		return err
	}
	mode := filepath.Join(root, "daemon.mode")
	if action == "serve" {
		return serveDaemon(root, mode)
	}

	// Serialize concurrent start/stop commands separately from the lifetime lock.
	control, err := os.OpenFile(filepath.Join(root, "daemon.control"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer control.Close()
	if err = platform.Lock(control); err != nil {
		return err
	}
	running, err := daemonRunning(root)
	if err != nil {
		return err
	}
	entry, err := loginPath()
	if err != nil {
		return err
	}
	_, statErr := os.Stat(entry)
	registered := statErr == nil
	if statErr != nil && !errors.Is(statErr, os.ErrNotExist) && action != "stop" {
		return statErr
	}
	if action == "status" {
		status := "stopped"
		if running {
			status = "running"
		}
		fmt.Printf("cx daemon %s · start at login: %t\n", status, registered)
		return nil
	}
	start := action != "stop"
	var cleanupErr error
	if start {
		exe, err := os.Executable()
		if err != nil {
			return err
		}
		if action == "login" {
			if _, err := os.Stat(mode); err != nil || running {
				return nil
			}
		} else {
			if _, err = load(); err != nil {
				return err
			}
			if _, err = exec.LookPath("codex"); err != nil {
				return err
			}
			data, err := loginEntry(runtime.GOOS, exe)
			if err != nil {
				return err
			}
			if err = privatefile.Write(entry, data); err != nil {
				return fmt.Errorf("register cx at login: %w", err)
			}
			// GUI logins may lack the shell's Codex and Node search paths.
			var dirs []string
			for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
				if filepath.IsAbs(dir) {
					dirs = append(dirs, dir)
				}
			}
			if err = privatefile.Write(mode, []byte(strings.Join(dirs, string(os.PathListSeparator)))); err != nil {
				if !registered {
					_ = removeIfPresent(entry)
				}
				return err
			}
			if running {
				fmt.Println("cx daemon running · start at login enabled")
				return nil
			}
		}
		cmd := exec.Command(exe, "daemon", "serve")
		cmd.Dir, cmd.SysProcAttr = root, platform.Detached()
		if err = cmd.Start(); err != nil {
			if !registered && action == "start" {
				_ = removeIfPresent(entry)
				_ = removeIfPresent(mode)
			}
			return err
		}
		defer cmd.Process.Release()
	} else {
		if err = removeIfPresent(mode); err != nil {
			return err
		}
		cleanupErr = removeIfPresent(entry)
		if !running {
			fmt.Println("cx daemon stopped")
			return cleanupErr
		}
	}
	label := "Stopping cx daemon"
	if start {
		label = "Starting cx daemon"
	}
	stop := spinner(label)
	defer stop()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); {
		time.Sleep(50 * time.Millisecond)
		running, err = daemonRunning(root)
		if err != nil {
			return err
		}
		if running == start {
			stop()
			if running {
				fmt.Println("cx daemon started · start at login enabled")
			} else {
				fmt.Println("cx daemon stopped")
			}
			return cleanupErr
		}
	}
	return fmt.Errorf("timed out waiting for daemon to %s", action)
}

func serveDaemon(root, mode string) error {
	f, err := daemonLock(root)
	if err != nil || f == nil {
		return err
	}
	defer f.Close()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				if _, err := os.Stat(mode); err != nil {
					cancel()
					return
				}
			}
		}
	}()
	log := &state{root: root}
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		data, err := os.ReadFile(mode)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if len(data) > 0 && filepath.IsAbs(filepath.SplitList(string(data))[0]) {
			if err := os.Setenv("PATH", string(data)); err != nil {
				return err
			}
		}
		s, err := load()
		if err != nil {
			log.report("daemon", "cannot load profiles or preferences, retrying next cycle")
		} else {
			s.maintain(ctx)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func (s *state) maintain(ctx context.Context) {
	// Finish all refreshes before issuing potentially slow warm-up requests.
	var owner string
	type candidate struct {
		row   account
		email string
	}
	var standby []candidate
	for i, result := range s.checkQuotas(ctx, true) {
		if ctx.Err() != nil {
			return
		}
		a := s.Accounts[i]
		row, email, err := result.row, result.email, result.err
		if err != nil {
			if ctx.Err() == nil {
				s.report(a.Name, "background account or quota check failed: "+err.Error())
			}
			continue
		}
		if a.Name == s.Selected {
			owner = email
		} else if email != "" {
			standby = append(standby, candidate{row, email})
		}
	}
	if owner == "" {
		return
	}
	for _, c := range standby {
		if ctx.Err() != nil {
			return
		}
		current, err := load()
		if err != nil || current.Selected != s.Selected {
			return
		}
		if !strings.EqualFold(c.email, owner) {
			s.warmStandby(ctx, c.row, c.email)
		}
	}
}
