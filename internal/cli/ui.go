package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

func duration(mins int64) string {
	if mins <= 0 {
		return "0m"
	}
	var parts []string
	if days := mins / 1440; days > 0 {
		parts = append(parts, fmt.Sprintf("%dd", days))
	}
	if hours := mins / 60 % 24; hours > 0 {
		parts = append(parts, fmt.Sprintf("%dh", hours))
	}
	if minutes := mins % 60; minutes > 0 {
		parts = append(parts, fmt.Sprintf("%dm", minutes))
	}
	return strings.Join(parts, " ")
}

func terminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func spinner(label string) func() {
	if !terminal(os.Stdout) || os.Getenv("TERM") == "dumb" {
		return func() {}
	}
	return animate(os.Stdout, label)
}

func animate(out io.Writer, label string) func() {
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-stop:
			return
		case <-time.After(200 * time.Millisecond):
		}
		tick := time.NewTicker(90 * time.Millisecond)
		defer tick.Stop()
		for {
			for _, frame := range "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏" {
				fmt.Fprintf(out, "\r%c %s", frame, label)
				select {
				case <-stop:
					fmt.Fprintf(out, "\r%*s\r", len(label)+2, "")
					return
				case <-tick.C:
				}
			}
		}
	}()
	return sync.OnceFunc(func() {
		close(stop)
		<-done
	})
}

func (s *state) meter(w window, t time.Time, compact bool) string {
	pct := 100 - w.Used
	text := fmt.Sprintf("%s %g%%", duration(w.Minutes), pct)
	if compact {
		return text
	}
	p := s.prefs.Dashboard
	label, color := "available", 32
	switch {
	case pct <= 0:
		label, color = "exhausted", 31
	case pct < float64(p.Critical):
		label, color = "very low", 91
	case pct <= float64(p.Warning):
		label, color = "low", 93
	}
	detail := text + " " + label
	if terminal(os.Stdout) && os.Getenv("NO_COLOR") == "" {
		detail = fmt.Sprintf("\033[%dm%s\033[0m", color, detail)
	}
	remaining := time.Unix(w.Reset, 0).Sub(t).Round(time.Minute)
	return fmt.Sprintf("%s · reset %s", detail, duration(int64(remaining/time.Minute)))
}

func (s *state) show(compact bool) {
	s.writeAccounts(os.Stdout, compact)
}

func (s *state) writeAccounts(out io.Writer, compact bool) {
	if len(s.Accounts) == 0 {
		fmt.Fprintln(out, "No accounts. Run cx auth to sign in.")
		return
	}
	now := time.Now()
	if compact {
		s.writeAccount(out, s.index(s.Selected), now, true)
		return
	}
	for _, desktop := range []bool{true, false} {
		heading := "OTHER ACCOUNTS"
		if desktop {
			heading = "DESKTOP"
		}
		for i, a := range s.Accounts {
			if a.desktop() != desktop {
				continue
			}
			if heading != "" {
				fmt.Fprintln(out, heading)
				heading = ""
			}
			s.writeAccount(out, i, now, false)
		}
	}
}

func (s *state) writeAccount(out io.Writer, i int, now time.Time, compact bool) {
	a := s.Accounts[i]
	chosen := a.Name == s.Selected
	if !compact {
		fmt.Fprintf(out, "%2s  ", s.number(i))
	}
	if a.Stale {
		fmt.Fprint(out, "⚠ ")
	}
	fmt.Fprint(out, a.Name)
	if !compact {
		if chosen {
			fmt.Fprint(out, " [selected]")
		}
		if a.Limits.Plan != "" {
			fmt.Fprint(out, " ", clean(a.Limits.Plan))
		}
	}
	if len(a.windows()) == 0 {
		fmt.Fprint(out, " · unknown")
	} else {
		expired := a.quotaExpired(now)
		if !expired && !a.available(now) {
			fmt.Fprint(out, " · limited")
		}
		for _, w := range a.windows() {
			fmt.Fprint(out, " · ", s.meter(w, now, compact || expired))
		}
		if !compact {
			fmt.Fprint(out, " · checked ", time.Unix(a.Checked, 0).Format("Jan 02 15:04"))
		}
	}
	fmt.Fprintln(out)
}

func dashboard(ctx context.Context, in *bufio.Scanner) error {
	for {
		s, err := load()
		if err != nil {
			return err
		}
		fmt.Println("\ncx  /  accounts")
		s.show(false)
		if len(s.Accounts) > 0 && s.needsFallback(s.Accounts[s.index(s.Selected)], time.Now()) {
			if next := s.firstAvailable(time.Now()); next != "" {
				fmt.Println("First available in your list:", next)
			} else {
				fmt.Println("No confirmed availability. Save progress with cx checkpoint TASK.")
			}
		}
		if !terminal(os.Stdin) {
			return nil
		}
		fmt.Print("\nuse NAME|NUMBER · up/down NAME|NUMBER · add NAME · restore NAME · refresh · q to close · quit to stop daemon and exit\n› ")
		if !in.Scan() {
			return in.Err()
		}
		args := strings.Fields(in.Text())
		if len(args) == 0 {
			continue
		}
		switch args[0] {
		case "quit":
			return daemon([]string{"stop"})
		case "q":
			return nil
		case "refresh", "r":
			err = s.refresh(ctx)
		case "use", "up", "down", "add", "restore":
			if len(args) == 2 {
				err = Run(args)
			} else {
				err = errors.New("expected an alias")
			}
		default:
			err = errors.New("unknown dashboard action")
		}
		if err != nil {
			fmt.Println(err)
		}
	}
}

func (s *state) firstAvailable(now time.Time) string {
	for _, a := range s.Accounts {
		if a.Name != s.Selected && s.standby(a, now) {
			return a.Name
		}
	}
	return ""
}
