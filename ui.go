package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

func duration(mins int64) string {
	if mins%1440 == 0 {
		return fmt.Sprintf("%dd", mins/1440)
	}
	if mins%60 == 0 {
		return fmt.Sprintf("%dh", mins/60)
	}
	return fmt.Sprintf("%dm", mins)
}

func terminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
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
	bars := max(0, min(10, int(pct/10)))
	detail := fmt.Sprintf("%s%s %s %s", strings.Repeat("█", bars), strings.Repeat("░", 10-bars), text, label)
	if terminal(os.Stdout) && os.Getenv("NO_COLOR") == "" {
		detail = fmt.Sprintf("\033[%dm%s\033[0m", color, detail)
	}
	return fmt.Sprintf("%s · reset %s", detail, time.Unix(w.Reset, 0).Sub(t).Round(time.Minute))
}

func (s *state) show(compact bool) {
	now := time.Now()
	for i, a := range s.Accounts {
		chosen := a.Name == s.Selected
		if compact && !chosen {
			continue
		}
		if !compact {
			fmt.Printf("%2d  ", i+1)
		}
		fmt.Print(a.Name)
		if !compact {
			if a.Name == primary {
				fmt.Print(" [primary]")
			}
			if chosen {
				fmt.Print(" [selected]")
			}
			if a.Limits.Plan != "" {
				fmt.Print(" ", clean(a.Limits.Plan))
			}
		}
		if len(a.windows()) == 0 {
			fmt.Print(" · unknown")
		} else {
			stale := a.stale(now)
			if stale {
				fmt.Print(" · stale")
			} else if !a.available(now) {
				fmt.Print(" · limited")
			}
			for _, w := range a.windows() {
				fmt.Print(" · ", s.meter(w, now, compact || stale))
			}
			if !compact {
				fmt.Print(" · checked ", time.Unix(a.Checked, 0).Format("Jan 02 15:04"))
			}
		}
		fmt.Println()
	}
}

func dashboard(ctx context.Context, in *bufio.Scanner) error {
	for {
		s, err := load()
		if err != nil {
			return err
		}
		fmt.Println("\ncx  /  accounts")
		s.show(false)
		selected := s.Accounts[s.index(s.Selected)]
		if !selected.stale(time.Now()) && len(selected.windows()) > 0 && !selected.available(time.Now()) {
			if next := s.firstAvailable(time.Now()); next != "" {
				fmt.Println("First available in your list:", next)
			} else {
				fmt.Println("No confirmed availability. Save progress with cx checkpoint TASK.")
			}
		}
		if !terminal(os.Stdin) {
			return nil
		}
		fmt.Print("\nuse NAME · up/down NAME · add NAME · restore NAME · refresh · q to close · quit to stop daemon and exit\n› ")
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
				err = run(args)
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
		if a.Name != s.Selected && a.available(now) {
			return a.Name
		}
	}
	return ""
}
