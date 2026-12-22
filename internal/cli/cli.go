package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/yhagus/cx/internal/mcp"
	"github.com/yhagus/cx/internal/platform"
	"github.com/yhagus/cx/internal/preferences"
)

const version = "1.7.0"

const help = `cx ` + version + ` · Codex profiles

cx                       Start Codex with automatic chat fallback across profiles
cx resume [THREAD_ID]    Pick a thread from this directory in any profile, open it with an available profile
cx fallback threshold [0-80]  Show or set the remaining quota percentage
cx dashboard             Open the interactive account dashboard
cx auth [NAME] [--desktop]  Sign in to a new profile
cx delete --stale [--yes]  Recheck and delete invalid logins
Account targets accept aliases, 1, d1, etc. Use --alias NAME for literal aliases.
cx add NAME              Create a profile and sign in through Codex
cx login NAME            Sign in again to a profile
cx use NAME              Select for future launches
cx up|down NAME          Move one position
cx restore NAME          Register a previously removed profile
cx remove NAME           Unregister, keeping files
cx delete NAME           Permanently delete a profile (preserves shared desktop files)
cx accounts | status     Cached listing or compact prompt
cx quota                 Refresh via Codex
cx start                 Refresh tokens and quota, warm standby accounts (uses quota), start at login
cx daemon status         Check the background process and login startup
cx quit                  Stop the daemon and disable login startup
cx watch                 Optional foreground quota refresh every 15 minutes
cx checkpoint TASK       Save a local note from stdin, end with EOF
cx recover TASK          Preview a saved note
cx handoff TASK          Review before starting a new thread
cx forget TASK           Delete a saved note
cx update                Install the latest stable cx binary
cx update --check        Check for updates without installing
cx config | doctor       Create preferences or inspect setup
cx --licenses            Show third-party license terms`

// Run executes a cx command with the arguments following the executable name.
func Run(args []string) error {
	if len(args) == 4 && args[0] == "_mcp" {
		root, err := base()
		if err != nil {
			return err
		}
		return mcp.Run(root, args[1], args[2], args[3])
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "help" || args[0] == "-h") {
		fmt.Println(help)
		return nil
	}
	if len(args) > 0 && args[0] == "fallback" {
		return fallbackCommand(args[1:])
	}
	if len(args) > 0 && args[0] == "update" {
		if len(args) > 2 || len(args) == 2 && args[1] != "--check" {
			return errors.New("usage: cx update [--check]")
		}
		return update(len(args) == 2)
	}
	if len(args) > 0 && args[0] == "daemon" {
		return daemon(args[1:])
	}
	if len(args) == 1 && args[0] == "start" {
		return daemon(args)
	}
	if len(args) == 1 && args[0] == "quit" {
		return daemon([]string{"stop"})
	}
	s, err := load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		if s.Selected == "" {
			return errors.New("no accounts. Run cx auth to sign in")
		}
		return s.supervise()
	}
	in := bufio.NewScanner(os.Stdin)
	if len(args) <= 2 && args[0] == "resume" {
		return s.resume(args[1:], in)
	}
	if len(args) == 1 && args[0] == "dashboard" {
		if running, _ := daemonRunning(s.root); running {
			fmt.Println("cx daemon running · showing cached quota")
			return dashboard(context.Background(), in)
		}
		if terminal(os.Stdout) {
			s.show(false)
		}
		if err = s.refresh(context.Background()); err != nil {
			return err
		}
		return dashboard(context.Background(), in)
	}
	if args[0] == "auth" {
		return s.auth(args[1:])
	}
	if args[0] == "delete" && len(args) >= 2 && args[1] == "--stale" {
		if len(args) > 3 || len(args) == 3 && args[2] != "--yes" {
			return errors.New("usage: cx delete --stale [--yes]")
		}
		return s.deleteStale(in, len(args) == 3)
	}
	switch args[0] {
	case "use", "login", "delete", "remove", "up", "down":
		if len(args) == 3 && args[1] == "--alias" {
			args = []string{args[0], args[2]}
		} else if len(args) == 2 && numbered.MatchString(args[1]) {
			name := s.resolve(args[1])
			if name == "" {
				return errors.New("unknown account number. Use --alias NAME for a literal alias")
			}
			args = []string{args[0], name}
		}
	}
	if len(args) == 2 {
		op, name := args[0], args[1]
		if !valid.MatchString(name) {
			return errors.New("invalid name")
		}
		switch op {
		case "add":
			if err := edit("add", name); err != nil {
				return err
			}
			cmd := exec.Command("codex", "login")
			cmd.Env = s.environment(name)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				return fmt.Errorf("profile %s created, sign-in failed: %w. Retry with cx login %s", name, err, name)
			}
			return nil
		case "restore", "use", "remove", "delete", "up", "down":
			return edit(op, name)
		case "login":
			if s.index(name) < 0 {
				return errors.New("login requires a registered account")
			}
			if err := change(func(current *state) error {
				i := current.index(name)
				if i < 0 {
					return errors.New("unknown alias")
				}
				current.Accounts[i] = account{Name: name, Desktop: current.Accounts[i].Desktop}
				return nil
			}); err != nil {
				return err
			}
			return s.launch(name, "login")
		case "checkpoint", "recover", "handoff", "forget":
			return s.note(op, name, in)
		}
	}
	if len(args) != 1 {
		return errors.New("see cx --help")
	}
	switch args[0] {
	case "accounts", "status":
		s.show(args[0] == "status")
	case "quota":
		if err = s.refresh(context.Background()); err != nil {
			return err
		}
		return Run([]string{"accounts"})
	case "watch":
		return watch()
	case "config":
		path, err := preferences.Ensure(s.root)
		if err != nil {
			return err
		}
		fmt.Println(path)
	case "doctor":
		path, err := exec.LookPath("codex")
		if err != nil {
			return err
		}
		fmt.Printf("Codex %s\nSelected %s\nProfile %s\nDesktop pairing unverified · no pairing changes requested\n", path, s.Selected, s.profile(s.Selected))
	default:
		return errors.New("see cx --help")
	}
	return nil
}

func (s *state) launch(name string, args ...string) error {
	path, err := exec.LookPath("codex")
	if err != nil {
		return err
	}
	s.shareSettingsOrWarn(name)
	return platform.Launch(path, append(s.chatArgs(name), args...), append(s.environment(name), s.mcp.Env...))
}

func (s *state) launchChat(name string, args ...string) error {
	if err := s.loadMCP(approveMCP); err != nil {
		return err
	}
	if err := s.saveLaunchProfile(name); err != nil {
		return err
	}
	return s.launch(name, args...)
}

func (s *state) note(op, task string, in *bufio.Scanner) error {
	path := s.notePath(task)
	switch op {
	case "forget":
		return os.Remove(path)
	case "checkpoint":
		fmt.Fprintln(os.Stderr, "Enter a non-sensitive task summary. End with Ctrl-D.")
		var b strings.Builder
		for in.Scan() {
			b.WriteString(in.Text())
			b.WriteByte('\n')
			if b.Len() > 16384 {
				return errors.New("checkpoint exceeds 16 KiB")
			}
		}
		if err := in.Err(); err != nil {
			return err
		}
		return s.saveNote(task, b.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	fmt.Println(task, info.ModTime().Format(time.RFC3339))
	fmt.Print(string(data))
	if op == "recover" {
		return nil
	}
	if !terminal(os.Stdin) || !terminal(os.Stdout) {
		return errors.New("review requires a terminal")
	}
	name, err := s.chooseLaunchProfile(context.Background())
	if err != nil {
		return err
	}
	fmt.Printf("Send this note to a new %s thread? Type yes: ", name)
	if !in.Scan() || in.Text() != "yes" {
		return in.Err()
	}
	return s.launchChat(name, "Continue from this reviewed task summary:\n"+string(data))
}

func watch() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ticker := time.NewTicker(15 * time.Minute)
	defer ticker.Stop()
	for {
		s, err := load()
		if err != nil {
			return err
		}
		if err = s.refresh(ctx); err != nil && ctx.Err() == nil {
			return err
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}
